package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type IdempotencyStore struct {
	pool *pgxpool.Pool
}

func NewIdempotencyStore(pool *pgxpool.Pool) *IdempotencyStore {
	return &IdempotencyStore{pool: pool}
}

func (s *IdempotencyStore) PruneIdempotencyKeys(ctx context.Context) (int64, error) {
	var n int64
	if err := s.pool.QueryRow(ctx, `SELECT public.prune_idempotency_keys()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to prune idempotency keys: %w", err)
	}
	return n, nil
}

// Claimed inside the write's transaction: a concurrent request with the same key waits
// for it to end, and a rollback or crash frees the key for the replay.
func claimIdempotencyKey(ctx context.Context, q *db.Queries, key uuid.UUID) error {
	if key == uuid.Nil {
		return nil
	}
	n, err := q.ClaimIdempotencyKey(ctx, key)
	if err != nil {
		return fmt.Errorf("failed to claim idempotency key: %w", err)
	}
	if n == 0 {
		return service.ErrRequestReplayed
	}
	return nil
}
