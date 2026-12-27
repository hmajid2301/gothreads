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

const (
	PhotoLightBatch  = 50
	PhotoLightBudget = 45 * time.Second
)

type PhotoLightCandidate struct {
	UserID   uuid.UUID
	ItemID   uuid.UUID
	PhotoID  uuid.NullUUID
	ImageURL string
}

type SetPhotoLuminanceInput struct {
	ItemID    uuid.UUID
	PhotoID   uuid.NullUUID
	ImageURL  string
	Luminance *float32
}

type PhotoLightStore interface {
	ListPhotosNeedingLight(ctx context.Context, limit int) ([]PhotoLightCandidate, error)
	SetPhotoLuminance(ctx context.Context, in SetPhotoLuminanceInput) error
}

type PhotoReader interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
}

type PhotoLightBackfill struct {
	logger *slog.Logger
	store  PhotoLightStore
	photos PhotoReader
	now    func() time.Time
}

type NewPhotoLightBackfillInput struct {
	Logger *slog.Logger
	Store  PhotoLightStore
	Photos PhotoReader
	Now    func() time.Time
}

func NewPhotoLightBackfill(in NewPhotoLightBackfillInput) *PhotoLightBackfill {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	return &PhotoLightBackfill{logger: in.Logger, store: in.Store, photos: in.Photos, now: now}
}

func (b *PhotoLightBackfill) Run(ctx context.Context) (int, error) {
	deadline := b.now().Add(PhotoLightBudget)
	done := 0
	for b.now().Before(deadline) {
		batch, err := b.store.ListPhotosNeedingLight(ctx, PhotoLightBatch)
		if err != nil {
			return done, fmt.Errorf("failed to list photos needing luminance: %w", err)
		}
		if len(batch) == 0 {
			return done, nil
		}
		for _, c := range batch {
			if err := ctx.Err(); err != nil {
				return done, fmt.Errorf("failed to finish measuring photos: %w", err)
			}
			if !b.now().Before(deadline) {
				return done, nil
			}
			luminance, err := b.measure(ctx, c)
			if err != nil {
				return done, err
			}
			userCtx := identity.SetInContext(ctx, identity.User{UserID: c.UserID, IsAuthenticated: true})
			if err := b.store.SetPhotoLuminance(userCtx, SetPhotoLuminanceInput{ItemID: c.ItemID, PhotoID: c.PhotoID, ImageURL: c.ImageURL, Luminance: luminance}); err != nil {
				return done, fmt.Errorf("failed to save photo luminance: %w", err)
			}
			done++
		}
	}
	return done, nil
}

// A missing or undecodable photo is saved as unknown so it isn't retried forever; any other read error stops the run for River to retry.
func (b *PhotoLightBackfill) measure(ctx context.Context, c PhotoLightCandidate) (*float32, error) {
	key, ok := strings.CutPrefix(c.ImageURL, imageProxyURL(""))
	if !ok || key == "" {
		return nil, nil
	}
	data, _, err := b.photos.GetImage(ctx, imageprocessing.ThumbnailKey(key, imageprocessing.ThumbnailWidth))
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("failed to read photo thumbnail %s: %w", key, err)
		}
		if data, _, err = b.photos.GetImage(ctx, key); err != nil {
			if !errors.Is(err, ErrNotFound) {
				return nil, fmt.Errorf("failed to read photo %s: %w", key, err)
			}
			b.logger.WarnContext(ctx, "photo to measure is missing", slog.String("image_url", c.ImageURL))
			return nil, nil
		}
	}
	luminance, measured, err := imageprocessing.MeasureLuminance(data)
	if err != nil {
		b.logger.WarnContext(ctx, "failed to measure photo luminance", slog.String("image_url", c.ImageURL), slog.Any("error", err))
	}
	if !measured {
		return nil, nil
	}
	return new(float32(luminance)), nil
}
