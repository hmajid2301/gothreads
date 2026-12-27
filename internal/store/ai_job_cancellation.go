package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
	"gothreads/internal/store/queue"
)

type AIJobCancellation struct {
	pool  *pgxpool.Pool
	queue *queue.Store
}

func NewAIJobCancellation(pool *pgxpool.Pool, queue *queue.Store) *AIJobCancellation {
	return &AIJobCancellation{pool: pool, queue: queue}
}

func (s *AIJobCancellation) CancelAIJob(ctx context.Context, in service.CancelAIJobInput) error {
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		id, err := db.New(tx).CancelAIJob(ctx, db.CancelAIJobParams{ID: in.ID, UserID: in.UserID, ResourceID: in.ResourceID, Kind: in.Kind})
		if err != nil || id == nil {
			return mapNotFound(err)
		}
		return s.queue.CancelTx(ctx, queue.CancelTxInput{Tx: tx, JobID: *id})
	})
	if err != nil {
		return fmt.Errorf("failed to cancel AI job: %w", err)
	}
	return nil
}
