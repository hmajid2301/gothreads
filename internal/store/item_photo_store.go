package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *ItemStore) CreateItemPhoto(ctx context.Context, params service.CreateItemPhotoParams) (service.ItemPhoto, error) {
	row, err := s.queries.CreateItemPhoto(ctx, db.CreateItemPhotoParams{
		ItemID:    params.ItemID,
		ImageUrl:  params.ImageURL,
		MaxPhotos: int32(params.MaxPhotos), //nolint:gosec // bounded by service.MaxItemPhotos
	})
	if err != nil {
		return service.ItemPhoto{}, fmt.Errorf("failed to create item photo: %w", mapNotFound(err))
	}
	return service.ItemPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: timeFromTimestamptz(row.CreatedAt)}, nil
}

func (s *ItemStore) DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) (string, error) {
	imageURL, err := s.queries.DeleteItemPhoto(ctx, db.DeleteItemPhotoParams{ID: photoID, ItemID: itemID})
	if err != nil {
		return "", fmt.Errorf("failed to delete item photo: %w", mapNotFound(err))
	}
	return imageURL, nil
}

func (s *ItemStore) SwapItemPhotoWithCover(ctx context.Context, itemID, photoID uuid.UUID) error {
	if _, err := s.queries.SwapItemPhotoWithCover(ctx, db.SwapItemPhotoWithCoverParams{ID: photoID, ItemID: itemID}); err != nil {
		return fmt.Errorf("failed to swap item photo with cover: %w", mapNotFound(err))
	}
	return nil
}

func (s *ItemStore) listItemPhotos(ctx context.Context, itemID uuid.UUID) ([]service.ItemPhoto, error) {
	rows, err := s.queries.ListItemPhotos(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item photos: %w", err)
	}
	photos := make([]service.ItemPhoto, len(rows))
	for i, r := range rows {
		photos[i] = service.ItemPhoto{ID: r.ID, ImageURL: r.ImageUrl, CreatedAt: timeFromTimestamptz(r.CreatedAt)}
	}
	return photos, nil
}
