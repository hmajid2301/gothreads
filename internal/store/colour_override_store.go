package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ColourOverrideStore struct {
	queries *db.Queries
}

func NewColourOverrideStore(pool *pgxpool.Pool) *ColourOverrideStore {
	return &ColourOverrideStore{queries: db.New(pool)}
}

func (s *ColourOverrideStore) ListColourOverrides(ctx context.Context) ([]service.ColourOverride, error) {
	rows, err := s.queries.ListColourOverrides(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list colour overrides: %w", err)
	}
	out := make([]service.ColourOverride, len(rows))
	for i, r := range rows {
		out[i] = service.ColourOverride{A: r.SwatchA, B: r.SwatchB, Verdict: r.Verdict, CreatedAt: r.CreatedAt.Time}
	}
	return out, nil
}

func (s *ColourOverrideStore) UpsertColourOverride(ctx context.Context, userID uuid.UUID, o service.ColourOverride) error {
	err := s.queries.UpsertColourOverride(ctx, db.UpsertColourOverrideParams{
		UserID: userID, SwatchA: o.A, SwatchB: o.B, Verdict: o.Verdict,
	})
	if err != nil {
		return fmt.Errorf("failed to upsert colour override: %w", err)
	}
	return nil
}

func (s *ColourOverrideStore) DeleteColourOverride(ctx context.Context, a, b string) error {
	if err := s.queries.DeleteColourOverride(ctx, db.DeleteColourOverrideParams{SwatchA: a, SwatchB: b}); err != nil {
		return fmt.Errorf("failed to delete colour override: %w", err)
	}
	return nil
}
