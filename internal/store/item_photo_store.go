package store

import (
	"context"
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
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockCurrentUserForWrite(ctx); err != nil {
			return err
		}
		if _, err := q.LockItemForPhoto(ctx, params.ItemID); err != nil {
			return err
		}
		imageURL := params.ImageURL
		if params.UploadKey != "" {
			if err := adoptItemImage(ctx, q, params.UploadKey); err != nil {
				return err
			}
			imageURL = fmt.Sprintf("%s%s", imageProxyPrefix, params.UploadKey)
		}
		var err error
		row, err = q.CreateItemPhoto(ctx, db.CreateItemPhotoParams{
			ItemID:    params.ItemID,
			ImageUrl:  imageURL,
			MaxPhotos: int32(params.MaxPhotos), //nolint:gosec // bounded by service.MaxItemPhotos
		})
		return err
	})
	if err != nil {
		return service.ItemPhoto{}, fmt.Errorf("failed to create item photo: %w", mapNotFound(err))
	}
	return service.ItemPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: timeFromTimestamptz(row.CreatedAt)}, nil
}

func (s *ItemTransactions) DeleteItemPhoto(ctx context.Context, input service.DeleteItemPhotoInput) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		url, err := q.DeleteItemPhoto(ctx, db.DeleteItemPhotoParams{ItemID: input.ItemID, ID: input.PhotoID})
		if err != nil {
			return mapNotFound(err)
		}
		return retireItemImage(ctx, q, url)
	})
	if err != nil {
		return fmt.Errorf("failed to remove item photo: %w", err)
	}
	return nil
}
