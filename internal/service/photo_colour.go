package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/imageprocessing"
)

type CoverPhotoCandidate struct {
	UserID   uuid.UUID
	ItemID   uuid.UUID
	ImageURL string
}

type SetCoverPhotoSwatchInput struct {
	ItemID   uuid.UUID
	ImageURL string
	Swatch   string
}

type CoverPhotoBatch struct {
	After uuid.UUID
	Limit int
}

type PhotoColourStore interface {
	ListCoverPhotosNeedingSwatch(ctx context.Context, in CoverPhotoBatch) ([]CoverPhotoCandidate, error)
	SetCoverPhotoSwatch(ctx context.Context, in SetCoverPhotoSwatchInput) (bool, error)
}

type PhotoColourBackfill struct {
	logger *slog.Logger
	store  PhotoColourStore
	photos PhotoReader
}

type NewPhotoColourBackfillInput struct {
	Logger *slog.Logger
	Store  PhotoColourStore
	Photos PhotoReader
}

func NewPhotoColourBackfill(in NewPhotoColourBackfillInput) *PhotoColourBackfill {
	return &PhotoColourBackfill{logger: in.Logger, store: in.Store, photos: in.Photos}
}

func (b *PhotoColourBackfill) Run(ctx context.Context) (int, error) {
	page := CoverPhotoBatch{Limit: 50}
	deadline := time.Now().Add(45 * time.Second)
	filled := 0
	var failures error
	for time.Now().Before(deadline) {
		batch, err := b.store.ListCoverPhotosNeedingSwatch(ctx, page)
		if err != nil {
			return filled, errors.Join(failures, fmt.Errorf("failed to list covers needing swatches: %w", err))
		}
		for _, cover := range batch {
			if err := ctx.Err(); err != nil {
				return filled, errors.Join(failures, fmt.Errorf("failed to finish checking covers: %w", err))
			}
			if time.Now().After(deadline) {
				return filled, failures
			}
			page.After = cover.ItemID
			updated, err := b.fill(ctx, cover)
			if err != nil {
				failures = errors.Join(failures, err)
			} else if updated {
				filled++
			}
		}
		if len(batch) < page.Limit {
			break
		}
	}
	return filled, failures
}

func (b *PhotoColourBackfill) fill(ctx context.Context, cover CoverPhotoCandidate) (bool, error) {
	swatch, err := b.measure(ctx, cover.ImageURL)
	if err != nil {
		return false, err
	}
	owner := identity.SetInContext(ctx, identity.User{UserID: cover.UserID, IsAuthenticated: true})
	updated, err := b.store.SetCoverPhotoSwatch(owner, SetCoverPhotoSwatchInput{ItemID: cover.ItemID, ImageURL: cover.ImageURL, Swatch: swatch})
	if err != nil {
		return false, fmt.Errorf("failed to save cover photo swatch for item %s: %w", cover.ItemID, err)
	}
	return updated && swatch != "", nil
}

func (b *PhotoColourBackfill) measure(ctx context.Context, imageURL string) (string, error) {
	key := strings.TrimPrefix(imageURL, imageProxyURL(""))
	data, _, err := b.photos.GetImage(ctx, imageprocessing.ThumbnailKey(key, imageprocessing.ThumbnailWidth))
	if errors.Is(err, ErrNotFound) {
		data, _, err = b.photos.GetImage(ctx, key)
	}
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read cover photo %s: %w", key, err)
	}
	swatch, err := imageprocessing.MeasureSwatch(data)
	if err != nil {
		b.logger.WarnContext(ctx, "failed to measure cover photo colour", slog.String("image_url", imageURL), slog.Any("error", err))
	}
	return swatch, nil
}
