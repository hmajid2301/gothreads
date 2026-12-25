package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func imageKeys(ctx context.Context, q *db.Queries) ([]string, error) {
	keys, err := q.ListImageKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list image keys: %w", err)
	}
	return keys, nil
}

type enqueuePurgeKeysInput struct {
	UserID uuid.UUID
	Keys   []string
}

func enqueuePurgeKeys(ctx context.Context, tx pgx.Tx, queue *storequeue.Store, in enqueuePurgeKeysInput) error {
	for _, batch := range service.BatchKeys(in.Keys) {
		_, err := queue.EnqueueTx(ctx, tx, storequeue.EnqueueInput{
			Kind:    service.AccountPurgeKeysJobKind,
			Payload: jobpayloads.AccountPurgeKeysJob{Keys: batch},
			UserID:  in.UserID.String(),
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue key purge: %w", err)
		}
	}
	return nil
}
