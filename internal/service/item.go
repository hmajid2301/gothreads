package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/db"
)

var (
	ErrItemNotFound = errors.New("item not found")
	ErrInvalidItem  = errors.New("invalid item data")
)

type ItemStore interface {
	CreateItem(ctx context.Context, params db.CreateItemParams) (db.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (db.Item, error)
	ListItems(ctx context.Context) ([]db.Item, error)
	UpdateItem(ctx context.Context, params db.UpdateItemParams) (db.Item, error)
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

func NewItemService(logger *slog.Logger, store ItemStore, uploads ItemUploadStore, photos ImageStorage, rembg BgRemover, analyzer ImageDescriber, matcher StyleMatcher, jobs ItemJobDispatcher) *ItemService {
	return &ItemService{
		logger:   logger,
		store:    store,
		uploads:  uploads,
		photos:   photos,
		rembg:    rembg,
		analyzer: analyzer,
		matcher:  matcher,
		jobs:     jobs,
	}
}

type Item struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Category    string    `json:"category"`
	Brand       string    `json:"brand,omitempty"`
	Color       string    `json:"color,omitempty"`
	Size        string    `json:"size,omitempty"`
	ImageURL    string    `json:"image_url,omitempty"`
}

type CreateItemInput struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	Category    string `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand       string `json:"brand" validate:"max=100"`
	Color       string `json:"color" validate:"max=50"`
	Size        string `json:"size" validate:"max=20"`
	ImageURL    string `json:"image_url" validate:"omitempty,url"`
}

type UpdateItemInput struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	Category    string `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand       string `json:"brand" validate:"max=100"`
	Color       string `json:"color" validate:"max=50"`
	Size        string `json:"size" validate:"max=20"`
	ImageURL    string `json:"image_url" validate:"omitempty,url"`
}

type AnalyzeUploadPayload struct {
	JobID             uuid.UUID `json:"job_id"`
	SourceImageKey    string    `json:"source_image_key"`
	SourceContentType string    `json:"source_content_type,omitempty"`
	SourceFilename    string    `json:"source_filename,omitempty"`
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

	var imageURL string
	detectedCT := http.DetectContentType(orientedBytes[:min(512, len(orientedBytes))])
	ext := extensionFromContentType(detectedCT)
	s3Key := fmt.Sprintf("items/%s/%s%s", userID.String(), placeholder.ID.String(), ext)

	if err := s.photos.UploadImage(ctx, userID, orientedBytes, s3Key, detectedCT); err != nil {
		_ = s.DeleteItem(ctx, placeholder.ID)
		return Item{}, fmt.Errorf("upload image: %w", err)
	}

	imageURL = fmt.Sprintf("/images/%s", s3Key)

	s.uploadCleanImage(ctx, userID, orientedBytes, s3Key, placeholder.ID)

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

func (s *ItemService) CreateItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	if input.Name == "" || input.Category == "" {
		return Item{}, ErrInvalidItem
	}

	params := db.CreateItemParams{
		UserID:      userID,
		Name:        input.Name,
		Category:    input.Category,
		Description: pgtype.Text{String: input.Description, Valid: input.Description != ""},
		Brand:       pgtype.Text{String: input.Brand, Valid: input.Brand != ""},
		Color:       pgtype.Text{String: input.Color, Valid: input.Color != ""},
		Size:        pgtype.Text{String: input.Size, Valid: input.Size != ""},
		ImageUrl:    pgtype.Text{String: input.ImageURL, Valid: input.ImageURL != ""},
	}

	item, err := s.store.CreateItem(ctx, params)
	if err != nil {
		return Item{}, fmt.Errorf("failed to create item: %w", err)
	}

	return toItem(item), nil
}

func (s *ItemService) GetItem(ctx context.Context, itemID uuid.UUID) (Item, error) {
	item, err := s.store.GetItem(ctx, itemID)
	if err != nil {
		if isNotFound(err) || isRLSViolation(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to get item: %w", err)
	}

	return toItem(item), nil
}

func (s *ItemService) ListItems(ctx context.Context) ([]Item, error) {
	items, err := s.store.ListItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}

	result := make([]Item, len(items))
	for i, item := range items {
		result[i] = toItem(item)
	}

	return result, nil
}

func (s *ItemService) UpdateItem(ctx context.Context, itemID uuid.UUID, input UpdateItemInput) (Item, error) {
	params := db.UpdateItemParams{
		ID:          itemID,
		Name:        input.Name,
		Description: pgtype.Text{String: input.Description, Valid: input.Description != ""},
		Category:    input.Category,
		Brand:       pgtype.Text{String: input.Brand, Valid: input.Brand != ""},
		Color:       pgtype.Text{String: input.Color, Valid: input.Color != ""},
		Size:        pgtype.Text{String: input.Size, Valid: input.Size != ""},
		ImageUrl:    pgtype.Text{String: input.ImageURL, Valid: input.ImageURL != ""},
	}

	item, err := s.store.UpdateItem(ctx, params)
	if err != nil {
		if isNotFound(err) || isRLSViolation(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to update item: %w", err)
	}

	return toItem(item), nil
}

func (s *ItemService) DeleteItem(ctx context.Context, itemID uuid.UUID) error {
	err := s.store.DeleteItem(ctx, itemID)
	if err != nil {
		return fmt.Errorf("failed to delete item: %w", err)
	}

	return nil
}

func isNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

func isRLSViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

func toItem(item db.Item) Item {
	return Item{
		ID:          item.ID,
		UserID:      item.UserID,
		Name:        item.Name,
		Description: item.Description.String,
		Category:    item.Category,
		Brand:       item.Brand.String,
		Color:       item.Color.String,
		Size:        item.Size.String,
		ImageURL:    item.ImageUrl.String,
	}
}

func extensionFromContentType(ct string) string {
	switch ct {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ".bin"
	}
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
