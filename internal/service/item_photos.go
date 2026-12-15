package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/db"
)

const MaxItemPhotos = 8

var (
	ErrItemPhotoLimit         = errors.New("item photo limit reached")
	ErrItemPhotoCommitUnknown = errors.New("item photo commit outcome is unknown")
)

type ItemPhoto struct {
	ID        uuid.UUID
	ImageURL  string
	CreatedAt time.Time
}

type CreateItemPhotoParams struct {
	ItemID    uuid.UUID
	ImageURL  string
	MaxPhotos int
}

type AddItemPhotoInput struct {
	UserID    uuid.UUID
	ItemID    uuid.UUID
	ImageData []byte
}

func (s *ItemService) AddItemPhoto(ctx context.Context, input AddItemPhotoInput) (ItemPhoto, error) {
	item, err := s.GetItem(ctx, input.ItemID)
	if err != nil {
		return ItemPhoto{}, err
	}
	if len(item.Photos) >= MaxItemPhotos {
		return ItemPhoto{}, ErrItemPhotoLimit
	}

	processed, err := imageprocessing.ProcessImage(input.ImageData)
	if err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to process item photo: %w", err)
	}

	media := imageprocessing.DetectMedia(processed)
	key := fmt.Sprintf("items/%s/photos/%s/%s%s", input.UserID.String(), input.ItemID.String(), uuid.Must(uuid.NewV7()).String(), media.Extension)
	if err := s.photos.UploadImage(ctx, input.UserID, processed, key, media.ContentType); err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to upload item photo: %w", err)
	}

	photo, err := s.transactions.CreateItemPhoto(ctx, CreateItemPhotoParams{ItemID: input.ItemID, ImageURL: imageProxyURL(key), MaxPhotos: MaxItemPhotos})
	if err != nil {
		if !errors.Is(err, ErrItemPhotoCommitUnknown) {
			_ = s.photos.DeleteImage(ctx, key)
		}
		if errors.Is(err, ErrNotFound) {
			return ItemPhoto{}, ErrItemPhotoLimit
		}
		return ItemPhoto{}, fmt.Errorf("failed to save item photo: %w", err)
	}
	return photo, nil
}

func (s *ItemService) DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) error {
	imageURL, err := s.queries.DeleteItemPhoto(ctx, db.DeleteItemPhotoParams{ItemID: itemID, ID: photoID})
	if err != nil {
		if isRowNotFound(err) {
			return ErrItemNotFound
		}
		return fmt.Errorf("failed to delete item photo: %w", err)
	}

	if key, ok := strings.CutPrefix(imageURL, imageProxyURL("")); ok && key != "" {
		if err := s.photos.DeleteImage(ctx, key); err != nil {
			s.logger.WarnContext(ctx, "failed to delete item photo object", slog.String("key", key), slog.Any("error", err))
		}
	}
	return nil
}

func (s *ItemService) SetItemPhotoAsCover(ctx context.Context, itemID, photoID uuid.UUID) error {
	if _, err := s.queries.SwapItemPhotoWithCover(ctx, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}); err != nil {
		if isRowNotFound(err) {
			return ErrItemNotFound
		}
		return fmt.Errorf("failed to set item photo as cover: %w", err)
	}
	return nil
}
