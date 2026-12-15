package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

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
	ListItems(ctx context.Context) ([]Item, error)
	ListArchivedItems(ctx context.Context) ([]Item, error)
	SearchItems(ctx context.Context, filter ItemFilter) ([]Item, error)
	ListItemFilterValues(ctx context.Context) (ItemFilterValues, error)
	ListMaterialNames(ctx context.Context) ([]string, error)
	UpdateItem(ctx context.Context, itemID uuid.UUID, input UpdateItemInput) (Item, error)
	SetItemImage(ctx context.Context, itemID uuid.UUID, imageURL string) (string, error)
	SetItemArchived(ctx context.Context, itemID uuid.UUID, archived bool) (Item, error)
	SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (Item, error)
	SetItemDraft(ctx context.Context, itemID uuid.UUID, draft bool) (Item, error)
	SetItemCareAI(ctx context.Context, itemID uuid.UUID, care string) error
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
	CreateItemPhoto(ctx context.Context, params CreateItemPhotoParams) (ItemPhoto, error)
	DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) (string, error)
	SwapItemPhotoWithCover(ctx context.Context, itemID, photoID uuid.UUID) error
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

type CareAdvisor interface {
	SuggestCare(ctx context.Context, item ai.CareItem) ([]string, error)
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
	care     CareAdvisor
	jobs     ItemJobDispatcher
	outfits  OutfitItemAppender
}

func (s *ItemService) WithOutfits(outfits OutfitItemAppender) *ItemService {
	s.outfits = outfits
	return s
}

type ItemImagePipeline struct {
	Storage           ImageStorage
	BackgroundRemover BgRemover
}

type ItemAI struct {
	Analyzer ImageDescriber
	Matcher  StyleMatcher
	Care     CareAdvisor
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
		care:     input.AI.Care,
		jobs:     input.Jobs,
	}
}

type Item struct {
	ID               uuid.UUID
	UserID           uuid.UUID
	Name             string
	Description      string
	Category         string
	Brand            string
	Color            string
	Size             string
	ImageURL         string
	WearCount        int
	Laundry          Laundry
	Price            *Money
	SourceURL        string
	AccessoryType    string
	Materials        []Material
	WashingDetails   string
	AcquiredOn       *time.Time
	LaundryThreshold *int
	OutdoorLayer     *bool
	CareAI           string
	Favourite        bool
	IsDraft          bool
	Seasons          []string
	Archived         bool
	CreatedAt        time.Time
	Photos           []ItemPhoto
}

type ItemFilter struct {
	Query    string
	Category string
	Brand    string
	Color    string
	Size     string
	Material string
	Archived bool
	Due      bool
	// Favourite and Season are preferences you browse by, not exclusions; untagged items only drop out while a season is chosen.
	Favourite bool
	Season    string
	DraftsOnly bool
}

func (f ItemFilter) Active() bool {
	return f.Query != "" || f.Category != "" || f.Brand != "" || f.Color != "" || f.Size != "" || f.Material != "" || f.Due || f.Favourite || f.Season != "" || f.DraftsOnly
}

type ItemFilterValues struct {
	Brands []string
	Colors []string
	Sizes     []string
	Materials []string
}

var AccessoryTypes = []string{"Bag", "Belt", "Hat", "Scarf", "Jewellery", "Watch", "Sunglasses", "Gloves", "Tie", "Socks", "Other"}

type Money struct {
	Minor    int64
	Currency string
}

func (m Money) Decimal() string {
	return fmt.Sprintf("%d.%02d", m.Minor/100, m.Minor%100)
}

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
	KeepBackground bool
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

	finalKey := s3Key
	if !input.KeepBackground {
		finalKey = s.uploadCleanImage(ctx, userID, orientedBytes, s3Key, placeholder.ID)
	}
	imageURL := imageProxyURLOrEmpty(finalKey)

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
	AccessoryType string
	Materials     []Material
	WashingDetails string
	LaundryThreshold *int
	OutdoorLayer     *bool
	Seasons          []string
	IsDraft          bool
}

func (s *ItemService) CreateItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	if input.Name == "" || (input.Category == "" && !input.IsDraft) {
		return Item{}, ErrInvalidItem
	}
	materials, err := NormalizeMaterials(input.Materials)
	if err != nil {
		return Item{}, err
	}
	input.Materials = materials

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

func (s *ItemService) SearchItems(ctx context.Context, filter ItemFilter) ([]Item, error) {
	items, err := s.store.SearchItems(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to search items: %w", err)
	}
	return items, nil
}

func (s *ItemService) ListItemFilterValues(ctx context.Context) (ItemFilterValues, error) {
	values, err := s.store.ListItemFilterValues(ctx)
	if err != nil {
		return ItemFilterValues{}, fmt.Errorf("failed to list item filter values: %w", err)
	}
	return values, nil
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
	Materials     []Material
	WashingDetails string
	AcquiredOn     *time.Time
	LaundryThreshold *int
	OutdoorLayer     *bool
	Seasons          []string
}

func (s *ItemService) SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (Item, error) {
	item, err := s.store.SetItemFavourite(ctx, itemID, favourite)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, err
	}
	return item, nil
}

func (s *ItemService) SetItemDraft(ctx context.Context, itemID uuid.UUID, draft bool) (Item, error) {
	item, err := s.store.SetItemDraft(ctx, itemID, draft)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, err
	}
	return item, nil
}

func (s *ItemService) PublishItem(ctx context.Context, itemID uuid.UUID) error {
	item, err := s.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	if item.Category == "" {
		return ErrInvalidItem
	}
	_, err = s.SetItemDraft(ctx, itemID, false)
	return err
}

func (s *ItemService) UpdateItem(ctx context.Context, itemID uuid.UUID, input UpdateItemInput) (Item, error) {
	if input.Category != "Accessories" {
		input.AccessoryType = ""
	}
	materials, err := NormalizeMaterials(input.Materials)
	if err != nil {
		return Item{}, err
	}
	input.Materials = materials
	item, err := s.store.UpdateItem(ctx, itemID, input)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to update item: %w", err)
	}

	return item, nil
}

func (s *ItemService) ReplaceItemImage(ctx context.Context, userID, itemID uuid.UUID, imageData []byte) (Item, error) {
	if _, err := s.GetItem(ctx, itemID); err != nil {
		return Item{}, err
	}

	oriented, err := imageprocessing.ProcessImage(imageData)
	if err != nil {
		oriented = imageData
	}
	key, err := s.uploadFinalAnalyzedImage(ctx, userID, oriented, false)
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

func (s *ItemService) CloneItem(ctx context.Context, userID, itemID uuid.UUID) (Item, error) {
	src, err := s.GetItem(ctx, itemID)
	if err != nil {
		return Item{}, err
	}

	imageURL := src.ImageURL
	copiedKey := ""
	if srcKey, ok := strings.CutPrefix(src.ImageURL, imageProxyURL("")); ok && srcKey != "" {
		copiedKey, err = s.copyImage(ctx, userID, srcKey)
		if err != nil {
			return Item{}, err
		}
		imageURL = imageProxyURL(copiedKey)
	}

	clone, err := s.store.CreateItem(ctx, userID, CreateItemInput{
		Name:          fmt.Sprintf("%s (copy)", src.Name),
		Description:   src.Description,
		Category:      src.Category,
		Brand:         src.Brand,
		Color:         src.Color,
		Size:          src.Size,
		ImageURL:      imageURL,
		Price:         src.Price,
		SourceURL:     src.SourceURL,
		AccessoryType: src.AccessoryType,
		Materials:     src.Materials,
		WashingDetails: src.WashingDetails,
		LaundryThreshold: src.LaundryThreshold,
		OutdoorLayer:     src.OutdoorLayer,
		// Seasons describe the garment, so a copy keeps them; the star is a personal pick and isn't copied.
		Seasons: src.Seasons,
	})
	if err != nil {
		if copiedKey != "" {
			_ = s.photos.DeleteImage(ctx, copiedKey)
		}
		return Item{}, fmt.Errorf("failed to create cloned item: %w", err)
	}

	return clone, nil
}

func (s *ItemService) copyImage(ctx context.Context, userID uuid.UUID, srcKey string) (string, error) {
	data, contentType, err := s.photos.GetImage(ctx, srcKey)
	if err != nil {
		return "", fmt.Errorf("failed to read image %s: %w", srcKey, err)
	}
	key := fmt.Sprintf("items/%s/%s%s", userID.String(), uuid.Must(uuid.NewV7()).String(), path.Ext(srcKey))
	if err := s.photos.UploadImage(ctx, userID, data, key, contentType); err != nil {
		return "", fmt.Errorf("failed to copy image: %w", err)
	}
	return key, nil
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
