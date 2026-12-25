package store

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

type AccountStore struct {
	pool  *pgxpool.Pool
	queue *storequeue.Store
	now   func() time.Time
}

func NewAccountStore(pool *pgxpool.Pool, queue *storequeue.Store) *AccountStore {
	return &AccountStore{pool: pool, queue: queue, now: time.Now}
}

func (s *AccountStore) ImageKeys(ctx context.Context) ([]string, error) {
	return imageKeys(ctx, db.New(s.pool))
}

func (s *AccountStore) DeleteAccount(ctx context.Context, confirm string) (uuid.UUID, error) {
	var userID uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		keys, err := imageKeys(ctx, q)
		if err != nil {
			return err
		}
		id, err := q.DeleteCurrentUser(ctx, confirm)
		if err != nil {
			return mapNotFound(err)
		}
		userID = id
		if err := enqueuePurgeKeys(ctx, tx, s.queue, enqueuePurgeKeysInput{UserID: id, Keys: keys}); err != nil {
			return err
		}

		_, err = s.queue.EnqueueTx(ctx, tx, storequeue.EnqueueInput{
			Kind:    service.AccountPurgeStorageJobKind,
			Payload: jobpayloads.AccountPurgeStorageJob{UserID: id},
			UserID:  id.String(),
			Options: storequeue.EnqueueOptions{ScheduledAt: s.now().Add(service.AccountPurgeDelay)},
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue storage purge: %w", err)
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}
