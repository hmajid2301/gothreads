package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type PhotoLightStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewPhotoLightStore(pool *pgxpool.Pool) *PhotoLightStore {
	return &PhotoLightStore{pool: pool, queries: db.New(pool)}
}

func (s *PhotoLightStore) ListPhotosNeedingLight(ctx context.Context, limit int) ([]service.PhotoLightCandidate, error) {
	rows, err := s.pool.Query(ctx, `SELECT user_id, item_id, photo_id, image_url FROM public.list_photos_needing_light($1)`, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query photos needing luminance: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[service.PhotoLightCandidate])
	if err != nil {
		return nil, fmt.Errorf("failed to read photos needing luminance: %w", err)
	}
	return out, nil
}

func (s *PhotoLightStore) SetPhotoLuminance(ctx context.Context, in service.SetPhotoLuminanceInput) error {
	var err error
	if in.PhotoID.Valid {
		_, err = s.queries.SetItemPhotoLuminance(ctx, db.SetItemPhotoLuminanceParams{ID: in.PhotoID.UUID, ImageUrl: in.ImageURL, Luminance: in.Luminance})
	} else {
		_, err = s.queries.SetItemImageLuminance(ctx, db.SetItemImageLuminanceParams{ID: in.ItemID, ImageUrl: &in.ImageURL, Luminance: in.Luminance})
	}
	if err != nil {
		return fmt.Errorf("failed to set photo luminance: %w", err)
	}
	return nil
}
