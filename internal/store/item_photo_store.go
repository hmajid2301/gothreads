package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ItemTransactions struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewItemTransactions(pool *pgxpool.Pool) *ItemTransactions {
	return &ItemTransactions{pool: pool, queries: db.New(pool)}
}

func (s *ItemTransactions) CreateItemPhoto(ctx context.Context, params service.CreateItemPhotoParams) (service.ItemPhoto, error) {
	var row db.CreateItemPhotoRow
	readyToCommit := false
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockCurrentUserForWrite(ctx); err != nil {
			return err
		}
		if _, err := q.LockItemForPhoto(ctx, params.ItemID); err != nil {
			return err
		}
		var err error
		row, err = q.CreateItemPhoto(ctx, db.CreateItemPhotoParams{
			ItemID:    params.ItemID,
			ImageUrl:  params.ImageURL,
			MaxPhotos: int32(params.MaxPhotos), //nolint:gosec // bounded by service.MaxItemPhotos
		})
		readyToCommit = err == nil
		return err
	})
	if err != nil {
		if readyToCommit && !errors.Is(err, pgx.ErrTxCommitRollback) {
			err = errors.Join(service.ErrItemPhotoCommitUnknown, err)
		}
		return service.ItemPhoto{}, fmt.Errorf("failed to create item photo: %w", mapNotFound(err))
	}
	return service.ItemPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: timeFromTimestamptz(row.CreatedAt)}, nil
}
