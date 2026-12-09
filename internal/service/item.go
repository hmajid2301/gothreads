package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

var (
	ErrItemNotFound = errors.New("item not found")
	ErrInvalidItem  = errors.New("invalid item data")
)

type ItemStore interface {
	CreateItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (Item, error)
	// ListItems returns only active items; ListArchivedItems only archived ones.
	ListItems(ctx context.Context) ([]Item, error)
	ListArchivedItems(ctx context.Context) ([]Item, error)
	UpdateItem(ctx context.Context, itemID uuid.UUID, input UpdateItemInput) (Item, error)
	// SetItemImage points the item at imageURL and returns its previous image
	// URL (empty if none). ErrNotFound when the item is missing or not visible.
	SetItemImage(ctx context.Context, itemID uuid.UUID, imageURL string) (string, error)
	// SetItemArchived archives or restores the item. ErrNotFound when the item
	// is missing or not visible.
	SetItemArchived(ctx context.Context, itemID uuid.UUID, archived bool) (Item, error)
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
}

type ImageStorage interface {
	UploadImage(ctx context.Context, userID uuid.UUID, data []byte, key string, contentType string) error
	GetImage(ctx context.Context, key string) ([]byte, string, error)
	DeleteImage(ctx context.Context, key string) error
}

type BgRemover interface {
	RemoveBackground(ctx context.Context, imageData []byte) ([]byte, error)
}

type ImageDescriber interface {
	AnalyzeImage(ctx context.Context, imageBase64 string) (ai.AnalyzeResult, error)
}

type StyleMatcher interface {
	FindStyleMatches(ctx context.Context, baseItem ai.ItemSummary, allItems []ai.ItemSummary, maxItems int) (ai.StyleMatchResult, error)
}

type ItemService struct {
	logger   *slog.Logger
	store    ItemStore
	uploads  ItemUploadStore
	photos   ImageStorage
	rembg    BgRemover
	analyzer ImageDescriber
	matcher  StyleMatcher
	jobs     ItemJobDispatcher
}

type ItemImagePipeline struct {
	Storage           ImageStorage
	BackgroundRemover BgRemover
}

type ItemAI struct {
	Analyzer ImageDescriber
	Matcher  StyleMatcher
}

type NewItemServiceInput struct {
	Logger  *slog.Logger
	Store   ItemStore
	Uploads ItemUploadStore
	Images  ItemImagePipeline
	AI      ItemAI
	Jobs    ItemJobDispatcher
}

func NewItemService(input NewItemServiceInput) *ItemService {
	return &ItemService{
		logger:   input.Logger,
		store:    input.Store,
		uploads:  input.Uploads,
		photos:   input.Images.Storage,
		rembg:    input.Images.BackgroundRemover,
		analyzer: input.AI.Analyzer,
		matcher:  input.AI.Matcher,
		jobs:     input.Jobs,
	}
}

type Item struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Name        string
	Description string
	Category    string
	Brand       string
	Color       string
	Size        string
	ImageURL    string
	WearCount   int
	Laundry     Laundry
	Price       *Money
	SourceURL   string
	// AccessoryType is the subtype of an Accessories item, empty otherwise.
	AccessoryType string
	Material      string
	// Archived items are hidden from the wardrobe, builder, AI and share links.
	Archived bool
}

// AccessoryTypes are the subtypes of the Accessories category.
var AccessoryTypes = []string{"Bag", "Belt", "Hat", "Scarf", "Jewellery", "Watch", "Sunglasses", "Gloves", "Tie", "Socks", "Other"}

// Money is an amount in minor units (pence, cents) of an ISO 4217 currency.
type Money struct {
	Minor    int64
	Currency string
}

// Decimal formats the amount as "12.34".
// shortcut: assumes 2 decimal places, wrong for JPY-style currencies; upgrade if one is needed.
func (m Money) Decimal() string {
	return fmt.Sprintf("%d.%02d", m.Minor/100, m.Minor%100)
}

// PerWear is the cost per wear, rounded half up. Unworn items cost their full price.
func (m Money) PerWear(wears int) Money {
	if wears < 1 {
		return m
	}
	n := int64(wears)
	return Money{Minor: (m.Minor + n/2) / n, Currency: m.Currency}
}

type UploadManualInput struct {
	Name        string
	Description string
	Category    string
	Brand       string
	Color       string
	Size        string
	ImageData   []byte
}

func (s *ItemService) UploadManual(ctx context.Context, userID uuid.UUID, input UploadManualInput) (Item, error) {
	orientedBytes, err := imageprocessing.ProcessImage(input.ImageData)
	if err != nil {
		orientedBytes = input.ImageData
	}

	placeholder, err := s.CreateItem(ctx, userID, CreateItemInput{
		Name:     input.Name,
		Category: input.Category,
	})
	if err != nil {
		return Item{}, fmt.Errorf("create item: %w", err)
	}

	media := imageprocessing.DetectMedia(orientedBytes)
	s3Key := fmt.Sprintf("items/%s/%s%s", userID.String(), placeholder.ID.String(), media.Extension)

	if err := s.photos.UploadImage(ctx, userID, orientedBytes, s3Key, media.ContentType); err != nil {
		_ = s.DeleteItem(ctx, placeholder.ID)
		return Item{}, fmt.Errorf("upload image: %w", err)
	}

	// The clean key differs from the raw one when the upload wasn't re-encoded
	// to PNG (WebP), and the raw image is then deleted, so use what it returns.
	imageURL := imageProxyURLOrEmpty(s.uploadCleanImage(ctx, userID, orientedBytes, s3Key, placeholder.ID))

	item, err := s.UpdateItem(ctx, placeholder.ID, UpdateItemInput{
		Name:        input.Name,
		Description: input.Description,
		Category:    input.Category,
		Brand:       input.Brand,
		Color:       input.Color,
		Size:        input.Size,
		ImageURL:    imageURL,
	})
	if err != nil {
		return Item{}, fmt.Errorf("update item: %w", err)
	}

	return item, nil
}

type CreateItemInput struct {
	Name        string
	Description string
	Category    string
	Brand       string
	Color       string
	Size        string
	ImageURL    string
	Price       *Money
	SourceURL   string
}

func (s *ItemService) CreateItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	if input.Name == "" || input.Category == "" {
		return Item{}, ErrInvalidItem
	}

	item, err := s.store.CreateItem(ctx, userID, input)
	if err != nil {
		return Item{}, fmt.Errorf("failed to create item: %w", err)
	}

	return item, nil
}

func (s *ItemService) GetItem(ctx context.Context, itemID uuid.UUID) (Item, error) {
	item, err := s.store.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to get item: %w", err)
	}

	return item, nil
}

func (s *ItemService) ListItems(ctx context.Context) ([]Item, error) {
	items, err := s.store.ListItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}

	return items, nil
}

func (s *ItemService) ListArchivedItems(ctx context.Context) ([]Item, error) {
	items, err := s.store.ListArchivedItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list archived items: %w", err)
	}

	return items, nil
}

func (s *ItemService) SetItemArchived(ctx context.Context, itemID uuid.UUID, archived bool) (Item, error) {
	item, err := s.store.SetItemArchived(ctx, itemID, archived)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item archived: %w", err)
	}

	return item, nil
}

func (s *ItemService) ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]Item, error) {
	items := make([]Item, 0, len(itemIDs))
	for _, itemID := range itemIDs {
		item, err := s.GetItem(ctx, itemID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				continue
			}
			return nil, fmt.Errorf("failed to get item %s: %w", itemID, err)
		}
		items = append(items, item)
	}

	return items, nil
}

type UpdateItemInput struct {
	Name          string
	Description   string
	Category      string
	Brand         string
	Color         string
	Size          string
	ImageURL      string
	Price         *Money
	SourceURL     string
	AccessoryType string
	Material      string
}

// UpdateItem replaces the item's details. An accessory type only applies to
// Accessories, so it is dropped when the item is in another category.
func (s *ItemService) UpdateItem(ctx context.Context, itemID uuid.UUID, input UpdateItemInput) (Item, error) {
	if input.Category != "Accessories" {
		input.AccessoryType = ""
	}
	item, err := s.store.UpdateItem(ctx, itemID, input)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to update item: %w", err)
	}

	return item, nil
}

// ReplaceItemImage swaps the item's photo. The new photo goes through the same
// orientation fix and background removal as uploads (keeping the original if
// removal fails) under a fresh key, so caches never serve the old image. The
// old image is deleted afterwards; failing to do so only logs.
func (s *ItemService) ReplaceItemImage(ctx context.Context, userID, itemID uuid.UUID, imageData []byte) (Item, error) {
	if _, err := s.GetItem(ctx, itemID); err != nil {
		return Item{}, err
	}

	oriented, err := imageprocessing.ProcessImage(imageData)
	if err != nil {
		oriented = imageData
	}
	key, err := s.uploadFinalAnalyzedImage(ctx, userID, oriented)
	if err != nil {
		return Item{}, fmt.Errorf("failed to upload replacement image: %w", err)
	}

	oldURL, err := s.store.SetItemImage(ctx, itemID, imageProxyURL(key))
	if err != nil {
		_ = s.photos.DeleteImage(ctx, key)
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item image: %w", err)
	}

	if oldKey, ok := strings.CutPrefix(oldURL, imageProxyURL("")); ok && oldKey != "" {
		if err := s.photos.DeleteImage(ctx, oldKey); err != nil {
			s.logger.WarnContext(ctx, "failed to delete replaced item image", slog.String("key", oldKey), slog.Any("error", err))
		}
	}

	return s.GetItem(ctx, itemID)
}

func (s *ItemService) DeleteItem(ctx context.Context, itemID uuid.UUID) error {
	err := s.store.DeleteItem(ctx, itemID)
	if err != nil {
		return fmt.Errorf("failed to delete item: %w", err)
	}

	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *ItemService) uploadCleanImage(ctx context.Context, userID uuid.UUID, rawBytes []byte, rawKey string, itemID uuid.UUID) string {
	cleanBytes, err := s.rembg.RemoveBackground(ctx, rawBytes)
	if err != nil {
		return rawKey
	}

	cleanKey := fmt.Sprintf("items/%s/%s.png", userID.String(), itemID.String())
	if err := s.photos.UploadImage(ctx, userID, cleanBytes, cleanKey, "image/png"); err != nil {
		return rawKey
	}

	if rawKey != cleanKey {
		_ = s.photos.DeleteImage(ctx, rawKey)
	}

	return cleanKey
}
