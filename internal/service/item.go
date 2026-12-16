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
	"gothreads/internal/store/db"
)

var (
	ErrItemNotFound = errors.New("item not found")
	ErrInvalidItem  = errors.New("invalid item data")
)

type ItemQueries interface {
	CreateItem(ctx context.Context, input db.CreateItemParams) (db.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (db.GetItemRow, error)
	ListItems(ctx context.Context, archived bool) ([]db.ListItemsRow, error)
	SearchItems(ctx context.Context, filter db.SearchItemsParams) ([]db.SearchItemsRow, error)
	ListItemFilterValues(ctx context.Context) ([]db.ListItemFilterValuesRow, error)
	MaterialNameReader
	UpdateItem(ctx context.Context, input db.UpdateItemParams) (db.Item, error)
	SetItemImage(ctx context.Context, input db.SetItemImageParams) (*string, error)
	SetItemArchived(ctx context.Context, input db.SetItemArchivedParams) (db.Item, error)
	SetItemFavourite(ctx context.Context, input db.SetItemFavouriteParams) (db.Item, error)
	SetItemDraft(ctx context.Context, input db.SetItemDraftParams) (db.Item, error)
	SetItemCareAI(ctx context.Context, input db.SetItemCareAIParams) (int64, error)
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
	DeleteItemPhoto(ctx context.Context, input db.DeleteItemPhotoParams) (string, error)
	ListItemPhotos(ctx context.Context, itemID uuid.UUID) ([]db.ListItemPhotosRow, error)
	SwapItemPhotoWithCover(ctx context.Context, input db.SwapItemPhotoWithCoverParams) (string, error)
}

type ItemTransactions interface {
	ItemJobCompleter
	CreateItemPhoto(ctx context.Context, params CreateItemPhotoParams) (ItemPhoto, error)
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
	logger       *slog.Logger
	queries      ItemQueries
	transactions ItemTransactions
	uploads      ItemUploadStore
	photos       ImageStorage
	rembg        BgRemover
	analyzer     ImageDescriber
	matcher      StyleMatcher
	care         CareAdvisor
	jobs         ItemJobDispatcher
	outfits      OutfitItemAppender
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
	Logger       *slog.Logger
	Queries      ItemQueries
	Transactions ItemTransactions
	Uploads      ItemUploadStore
	Images       ItemImagePipeline
	AI           ItemAI
	Jobs         ItemJobDispatcher
}

func NewItemService(input NewItemServiceInput) *ItemService {
	return &ItemService{
		logger:       input.Logger,
		queries:      input.Queries,
		transactions: input.Transactions,
		uploads:      input.Uploads,
		photos:       input.Images.Storage,
		rembg:        input.Images.BackgroundRemover,
		analyzer:     input.AI.Analyzer,
		matcher:      input.AI.Matcher,
		care:         input.AI.Care,
		jobs:         input.Jobs,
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
	Size             ItemSize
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
	Size     *Size
	Material string
	Archived bool
	Due      bool
	// Favourite and Season are preferences you browse by, not exclusions; untagged items only drop out while a season is chosen.
	Favourite  bool
	Season     string
	DraftsOnly bool
}

func (f ItemFilter) Active() bool {
	return f.Query != "" || f.Category != "" || f.Brand != "" || f.Color != "" || f.Size != nil || f.Material != "" || f.Due || f.Favourite || f.Season != "" || f.DraftsOnly
}

type ItemFilterValues struct {
	Brands    []string
	Colors    []string
	Sizes     []Size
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
	Name           string
	Description    string
	Category       string
	Brand          string
	Color          string
	Size           ItemSize
	ImageData      []byte
	KeepBackground bool
}

func (s *ItemService) UploadManual(ctx context.Context, userID uuid.UUID, input UploadManualInput) (Item, error) {
	if _, err := NormalizeItemSize(input.Category, input.Size); err != nil {
		return Item{}, err
	}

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
	Name             string
	Description      string
	Category         string
	Brand            string
	Color            string
	Size             ItemSize
	ImageURL         string
	Price            *Money
	SourceURL        string
	AccessoryType    string
	Materials        []Material
	WashingDetails   string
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
	size, err := NormalizeItemSize(input.Category, input.Size)
	if err != nil {
		return Item{}, err
	}
	input.Size = size

	item, err := s.insertItem(ctx, userID, input)
	if err != nil {
		return Item{}, fmt.Errorf("failed to create item: %w", err)
	}

	return item, nil
}

func (s *ItemService) GetItem(ctx context.Context, itemID uuid.UUID) (Item, error) {
	row, err := s.queries.GetItem(ctx, itemID)
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to get item: %w", err)
	}
	photos, err := s.queries.ListItemPhotos(ctx, itemID)
	if err != nil {
		return Item{}, fmt.Errorf("failed to list item photos: %w", err)
	}
	item := ItemFromRow(row.Item)
	item.Laundry.Threshold = int(row.LaundryThreshold)
	item.Photos = make([]ItemPhoto, len(photos))
	for i, photo := range photos {
		item.Photos[i] = ItemPhoto{ID: photo.ID, ImageURL: photo.ImageUrl, CreatedAt: rowTimestamp(photo.CreatedAt)}
	}
	return item, nil
}

func (s *ItemService) ListItems(ctx context.Context) ([]Item, error) {
	items, err := s.listItems(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}

	return items, nil
}

func (s *ItemService) SearchItems(ctx context.Context, filter ItemFilter) ([]Item, error) {
	rows, err := s.queries.SearchItems(ctx, itemSearchParams(filter))
	if err != nil {
		return nil, fmt.Errorf("failed to search items: %w", err)
	}
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = ItemFromRow(row.Item)
		items[i].Laundry.Threshold = int(row.LaundryThreshold)
	}
	return items, nil
}

func (s *ItemService) ListItemFilterValues(ctx context.Context) (ItemFilterValues, error) {
	rows, err := s.queries.ListItemFilterValues(ctx)
	if err != nil {
		return ItemFilterValues{}, fmt.Errorf("failed to list item filter values: %w", err)
	}
	var values ItemFilterValues
	for _, row := range rows {
		switch row.Facet {
		case "brand":
			values.Brands = append(values.Brands, row.Value)
		case "color":
			values.Colors = append(values.Colors, row.Value)
		case "size":
			if size, ok := ParseSizeKey(row.Value); ok {
				values.Sizes = append(values.Sizes, size)
			}
		case "material":
			values.Materials = append(values.Materials, row.Value)
		}
	}
	SortSizes(values.Sizes)
	return values, nil
}

func (s *ItemService) ListArchivedItems(ctx context.Context) ([]Item, error) {
	items, err := s.listItems(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("failed to list archived items: %w", err)
	}

	return items, nil
}

func (s *ItemService) SetItemArchived(ctx context.Context, itemID uuid.UUID, archived bool) (Item, error) {
	row, err := s.queries.SetItemArchived(ctx, db.SetItemArchivedParams{ID: itemID, Archived: archived})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item archived: %w", err)
	}
	return ItemFromRow(row), nil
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
	Name             string
	Description      string
	Category         string
	Brand            string
	Color            string
	Size             ItemSize
	ImageURL         string
	Price            *Money
	SourceURL        string
	AccessoryType    string
	Materials        []Material
	WashingDetails   string
	AcquiredOn       *time.Time
	LaundryThreshold *int
	OutdoorLayer     *bool
	Seasons          []string
}

func (s *ItemService) SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (Item, error) {
	row, err := s.queries.SetItemFavourite(ctx, db.SetItemFavouriteParams{ID: itemID, Favourite: favourite})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item favourite: %w", err)
	}
	return ItemFromRow(row), nil
}

func (s *ItemService) SetItemDraft(ctx context.Context, itemID uuid.UUID, draft bool) (Item, error) {
	row, err := s.queries.SetItemDraft(ctx, db.SetItemDraftParams{ID: itemID, IsDraft: draft})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item draft: %w", err)
	}
	return ItemFromRow(row), nil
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
	size, err := NormalizeItemSize(input.Category, input.Size)
	if err != nil {
		return Item{}, err
	}
	input.Size = size
	params, err := itemUpdateParams(itemID, input)
	if err != nil {
		return Item{}, err
	}
	row, err := s.queries.UpdateItem(ctx, params)
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to update item: %w", err)
	}
	return ItemFromRow(row), nil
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

	oldURL, err := s.queries.SetItemImage(ctx, db.SetItemImageParams{ID: itemID, ImageUrl: imageProxyURL(key)})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, key)
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item image: %w", err)
	}

	if oldKey, ok := strings.CutPrefix(rowString(oldURL), imageProxyURL("")); ok && oldKey != "" {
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

	clone, err := s.insertItem(ctx, userID, CreateItemInput{
		Name:             fmt.Sprintf("%s (copy)", src.Name),
		Description:      src.Description,
		Category:         src.Category,
		Brand:            src.Brand,
		Color:            src.Color,
		Size:             src.Size,
		ImageURL:         imageURL,
		Price:            src.Price,
		SourceURL:        src.SourceURL,
		AccessoryType:    src.AccessoryType,
		Materials:        src.Materials,
		WashingDetails:   src.WashingDetails,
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
	err := s.queries.DeleteItem(ctx, itemID)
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
