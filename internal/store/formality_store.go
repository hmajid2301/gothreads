package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type FormalityStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewFormalityStore(pool *pgxpool.Pool) *FormalityStore {
	return &FormalityStore{pool: pool, queries: db.New(pool)}
}

func (s *FormalityStore) ListItemsMissingFormality(ctx context.Context, limit int) ([]service.Item, error) {
	rows, err := s.queries.ListItemsMissingFormality(ctx, int32(limit))
	if err != nil {
		return nil, fmt.Errorf("failed to list items missing formality: %w", err)
	}
	items := make([]service.Item, len(rows))
	for i, row := range rows {
		items[i] = service.Item{
			ID:            row.ID,
			Name:          row.Name,
			Category:      row.Category,
			AccessoryType: ptrToString(row.AccessoryType),
			OuterwearType: ptrToString(row.OuterwearType),
			Brand:         ptrToString(row.Brand),
			Description:   ptrToString(row.Description),
			ImageURL:      ptrToString(row.ImageUrl),
		}
		var materials []service.Material
		if json.Unmarshal(row.Materials, &materials) == nil && len(materials) > 0 {
			items[i].Materials = materials
		}
	}
	return items, nil
}

func (s *FormalityStore) CountItemsMissingFormality(ctx context.Context) (int, error) {
	n, err := s.queries.CountItemsMissingFormality(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to count items missing formality: %w", err)
	}
	return int(n), nil
}

func (s *FormalityStore) ListPendingFormalityItems(ctx context.Context, ids []uuid.UUID) ([]service.Item, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.queries.ListItemsMissingFormalityByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list pending formality items: %w", err)
	}
	items := make([]service.Item, len(rows))
	for i, row := range rows {
		items[i] = service.ItemFromRow(row)
	}
	return items, nil
}

func (s *FormalityStore) ReviewItemFormality(ctx context.Context, choices []service.FormalitySuggestion) (int, error) {
	set := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		for _, choice := range choices {
			var formality *string
			if choice.Formality != "" {
				formality = &choice.Formality
			}
			setNow, err := q.ReviewItemFormality(ctx, db.ReviewItemFormalityParams{ID: choice.ItemID, Formality: formality})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to review item formality %s: %w", choice.ItemID, err)
			}
			if setNow {
				set++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return set, nil
}
