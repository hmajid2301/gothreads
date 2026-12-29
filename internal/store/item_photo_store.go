package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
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

func (s *ItemTransactions) CompleteItemPhotoJob(ctx context.Context, input service.CompleteItemPhotoJobInput) (service.CompleteItemPhotoJobResult, error) {
	var result service.CompleteItemPhotoJobResult
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockCurrentUserForWrite(ctx); err != nil {
			return fmt.Errorf("failed to lock item photo job owner: %w", mapNotFound(err))
		}
		job, err := q.LockItemJob(ctx, db.LockItemJobParams{ID: input.JobID, UserID: input.UserID, Kind: service.ItemPhotoJobKind})
		if err != nil {
			return fmt.Errorf("failed to lock item photo job: %w", mapNotFound(err))
		}
		if job.Status == db.JobStatusCompleted {
			return nil
		}
		if _, err := q.LockItemForPhoto(ctx, input.ItemID); err != nil {
			return fmt.Errorf("failed to lock item for photo: %w", mapItemNotFound(err))
		}
		item, err := q.GetItem(ctx, input.ItemID)
		if err != nil {
			return fmt.Errorf("failed to get item for photo: %w", mapItemNotFound(err))
		}
		makeCover := input.MakeCover || item.Item.ImageUrl == nil || *item.Item.ImageUrl == ""
		if input.ExistingPhotoURL != "" {
			makeCover = item.Item.ImageUrl != nil && *item.Item.ImageUrl == input.ExistingPhotoURL
			if !makeCover {
				photos, err := q.ListItemPhotos(ctx, input.ItemID)
				if err != nil {
					return fmt.Errorf("failed to list photos for the original: %w", err)
				}
				if itemPhotoID(photos, input.ExistingPhotoURL) == uuid.Nil {
					return service.ErrItemNotFound
				}
			}
		}
		if err := adoptItemImage(ctx, q, input.UploadKey); err != nil {
			return err
		}
		row, err := q.CreateItemPhoto(ctx, db.CreateItemPhotoParams{
			ItemID:    input.ItemID,
			ImageUrl:  fmt.Sprintf("%s%s", imageProxyPrefix, input.UploadKey),
			MaxPhotos: int32(input.MaxPhotos), //nolint:gosec // bounded by service.MaxItemPhotos
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return service.ErrItemPhotoLimit
		}
		if err != nil {
			return fmt.Errorf("failed to create item photo: %w", err)
		}
		if _, err := q.SetItemPhotoLuminance(ctx, db.SetItemPhotoLuminanceParams{ID: row.ID, ImageUrl: row.ImageUrl, Luminance: input.PhotoLuminance}); err != nil {
			return fmt.Errorf("failed to record item photo luminance: %w", err)
		}
		result.Photo = service.ItemPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: timeFromTimestamptz(row.CreatedAt), Luminance: input.PhotoLuminance}
		if makeCover {
			if _, err := q.SwapItemPhotoWithCover(ctx, db.SwapItemPhotoWithCoverParams{ItemID: input.ItemID, ID: row.ID}); err != nil {
				return fmt.Errorf("failed to make item photo the cover: %w", err)
			}
			if input.PhotoSwatch != "" {
				if _, err := q.SetCoverPhotoSwatch(ctx, db.SetCoverPhotoSwatchParams{ItemID: input.ItemID, ImageUrl: row.ImageUrl, Swatch: input.PhotoSwatch}); err != nil {
					return fmt.Errorf("failed to save cover photo swatch: %w", err)
				}
			}
			// The swap deletes the photo row or rewrites it to hold the old cover, so its ID no longer names this photo.
			result.Photo.ID = uuid.Nil
			result.BecameCover = true
		}
		if input.ExistingPhotoURL == "" {
			if _, err := q.ClaimJobUploadOriginals(ctx, uuid.NullUUID{UUID: input.JobID, Valid: true}); err != nil {
				return fmt.Errorf("failed to claim item photo original: %w", err)
			}
		}
		jobResult, err := json.Marshal(jobpayloads.ItemPhotoResult{
			PhotoURL: row.ImageUrl, Cover: result.BecameCover, BackgroundKept: input.BackgroundKept,
		})
		if err != nil {
			return fmt.Errorf("failed to marshal item photo result: %w", err)
		}
		if err := (&ItemUploadStore{queries: q}).MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: input.JobID, Result: jobResult}); err != nil {
			return fmt.Errorf("failed to complete item photo job: %w", err)
		}
		return nil
	})
	if err != nil {
		return service.CompleteItemPhotoJobResult{}, fmt.Errorf("failed to save item photo job result: %w", err)
	}
	return result, nil
}

func (s *ItemTransactions) UndoPhotoBackground(ctx context.Context, input service.UndoPhotoBackgroundInput) (bool, error) {
	var changedCover bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if input.ReviewJobID != uuid.Nil {
			n, err := q.MarkPhotoBackgroundReviewed(ctx, db.MarkPhotoBackgroundReviewedParams{
				JobID: input.ReviewJobID, UserID: identity.GetFromContext(ctx).UserID,
			})
			if err != nil {
				return err
			}
			if n == 0 {
				return service.ErrItemNotFound
			}
		}
		if _, err := q.LockItemForPhoto(ctx, input.ItemID); err != nil {
			return mapItemNotFound(err)
		}
		item, err := q.GetItem(ctx, input.ItemID)
		if err != nil {
			return mapItemNotFound(err)
		}
		photos, err := q.ListItemPhotos(ctx, input.ItemID)
		if err != nil {
			return err
		}
		var cover string
		if item.Item.ImageUrl != nil {
			cover = *item.Item.ImageUrl
		}
		originalID := itemPhotoID(photos, input.OriginalURL)
		if input.OriginalURL != cover && originalID == uuid.Nil {
			return service.ErrItemNotFound
		}
		cutoutID := itemPhotoID(photos, input.CutoutURL)
		if cover == input.CutoutURL {
			if _, err := q.SwapItemPhotoWithCover(ctx, db.SwapItemPhotoWithCoverParams{ItemID: input.ItemID, ID: originalID}); err != nil {
				return mapItemNotFound(err)
			}
			cutoutID, changedCover = originalID, true
		}
		if cutoutID == uuid.Nil {
			return service.ErrItemNotFound
		}
		url, err := q.DeleteItemPhoto(ctx, db.DeleteItemPhotoParams{ItemID: input.ItemID, ID: cutoutID})
		if err != nil {
			return mapItemNotFound(err)
		}
		return retireItemImage(ctx, q, url)
	})
	if err != nil {
		return false, fmt.Errorf("failed to undo photo background removal: %w", err)
	}
	return changedCover, nil
}

func itemPhotoID(photos []db.ListItemPhotosRow, url string) uuid.UUID {
	for _, photo := range photos {
		if photo.ImageUrl == url {
			return photo.ID
		}
	}
	return uuid.Nil
}

func mapItemNotFound(err error) error {
	if errors.Is(mapNotFound(err), service.ErrNotFound) {
		return service.ErrItemNotFound
	}
	return err
}
