package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/store/db"
)

type OutfitDraftWriter struct {
	pool *pgxpool.Pool
}

func NewOutfitDraftWriter(pool *pgxpool.Pool) *OutfitDraftWriter {
	return &OutfitDraftWriter{pool: pool}
}

func (s *OutfitDraftWriter) UpdateOutfitDraft(ctx context.Context, params db.UpdateOutfitParams) (db.UpdateOutfitRow, error) {
	var row db.UpdateOutfitRow
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.LockOutfitDraft(ctx, params.ID); err != nil {
			return fmt.Errorf("failed to lock outfit draft: %w", err)
		}
		// Use a fresh snapshot after waiting for an attachment to commit.
		var err error
		row, err = q.UpdateOutfit(ctx, params)
		return err
	})
	if err != nil {
		return db.UpdateOutfitRow{}, err
	}
	return row, nil
}
