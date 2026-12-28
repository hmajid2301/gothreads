package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type PhotoColourStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewPhotoColourStore(pool *pgxpool.Pool) *PhotoColourStore {
	return &PhotoColourStore{pool: pool, queries: db.New(pool)}
}

func (s *PhotoColourStore) ListCoverPhotosNeedingSwatch(ctx context.Context, in service.CoverPhotoBatch) ([]service.CoverPhotoCandidate, error) {
	rows, err := s.pool.Query(ctx, `SELECT user_id, item_id, image_url FROM public.list_cover_photos_needing_swatch($1, $2)`, in.After, in.Limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query covers needing swatches: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[service.CoverPhotoCandidate])
	if err != nil {
		return nil, fmt.Errorf("failed to read covers needing swatches: %w", err)
	}
	return out, nil
}

func (s *PhotoColourStore) SetCoverPhotoSwatch(ctx context.Context, in service.SetCoverPhotoSwatchInput) (bool, error) {
	n, err := s.queries.SetCoverPhotoSwatch(ctx, db.SetCoverPhotoSwatchParams{ItemID: in.ItemID, ImageUrl: in.ImageURL, Swatch: in.Swatch})
	if err != nil {
		return false, fmt.Errorf("failed to write cover photo swatch: %w", err)
	}
	return n > 0, nil
}
