package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type TasteStore struct {
	pool *pgxpool.Pool
}

func NewTasteStore(pool *pgxpool.Pool) *TasteStore {
	return &TasteStore{pool: pool}
}

func (s *TasteStore) InsertTasteSignals(ctx context.Context, signals []service.TasteSignal) error {
	params := make([]db.InsertTasteSignalParams, len(signals))
	for i, sig := range signals {
		signalContext := sig.Context
		if signalContext == nil {
			signalContext = map[string]string{}
		}
		raw, err := json.Marshal(signalContext)
		if err != nil {
			return fmt.Errorf("failed to encode taste signal context: %w", err)
		}
		params[i] = db.InsertTasteSignalParams{
			Kind:     sig.Kind,
			ItemID:   optionalUUID(sig.ItemID),
			OutfitID: optionalUUID(sig.OutfitID),
			Weight:   int16(sig.Weight), //nolint:gosec // service bounds weight to -10..10
			Context:  raw,
		}
	}

	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		for _, p := range params {
			if err := q.InsertTasteSignal(ctx, p); err != nil {
				return fmt.Errorf("failed to insert %s taste signal: %w", p.Kind, err)
			}
		}
		return nil
	})
}

func (s *TasteStore) PruneTasteSignals(ctx context.Context) (int64, error) {
	var n int64
	if err := s.pool.QueryRow(ctx, `SELECT public.prune_taste_signals()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to prune taste signals: %w", err)
	}
	return n, nil
}

func optionalUUID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil}
}
