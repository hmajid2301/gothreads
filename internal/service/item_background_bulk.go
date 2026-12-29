package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/store/db"
)

type BulkPhotoBackgroundResult struct {
	BatchID                 uuid.UUID
	Queued, Skipped, Failed int
}

type PhotoBackgroundReview struct {
	ItemID, JobID                    uuid.UUID
	ItemName, OriginalURL, CutoutURL string
}

type PhotoBackgroundBatch struct {
	ID              uuid.UUID
	Pending, Failed int
	HasNotice       bool
	Photos          []PhotoBackgroundReview
}

func (s *ItemService) QueueBulkPhotoBackgrounds(ctx context.Context, ids []uuid.UUID) (BulkPhotoBackgroundResult, error) {
	if !identity.GetFromContext(ctx).IsAuthenticated {
		return BulkPhotoBackgroundResult{}, ErrItemNotFound
	}
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return BulkPhotoBackgroundResult{}, ErrInvalidBulkEdit
	}
	batchID, err := uuid.NewV7()
	if err != nil {
		return BulkPhotoBackgroundResult{}, fmt.Errorf("failed to allocate background removal batch: %w", err)
	}
	result := BulkPhotoBackgroundResult{BatchID: batchID}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		_, err := s.QueuePhotoBackground(ctx, QueuePhotoBackgroundInput{ItemID: id, BatchID: batchID})
		switch {
		case err == nil:
			result.Queued++
		case errors.Is(err, ErrItemNotFound), errors.Is(err, ErrPhotoBackgroundUnavailable), errors.Is(err, ErrPhotoBackgroundQueued), errors.Is(err, ErrItemPhotoLimit):
			result.Skipped++
		default:
			result.Failed++
			s.logger.ErrorContext(ctx, "failed to queue bulk background removal photo", "item_id", id, "batch_id", batchID, "error", err)
		}
	}
	if result.Queued > 0 {
		user := identity.GetFromContext(ctx)
		if err := s.queries.SealPhotoBackgroundBatch(ctx, db.SealPhotoBackgroundBatchParams{UserID: user.UserID, BatchID: batchID.String()}); err != nil {
			return result, fmt.Errorf("failed to seal background removal batch: %w", err)
		}
	}
	return result, nil
}

func (s *ItemService) PhotoBackgroundBatches(ctx context.Context) ([]PhotoBackgroundBatch, error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return nil, ErrItemNotFound
	}
	rows, err := s.queries.ListPhotoBackgroundReview(ctx, user.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to load background removal review: %w", err)
	}
	var batches []PhotoBackgroundBatch
	indexes := make(map[uuid.UUID]int)
	for _, row := range rows {
		id := uuid.FromStringOrNil(row.BatchID)
		if id == uuid.Nil {
			continue
		}
		index, ok := indexes[id]
		if !ok {
			index = len(batches)
			indexes[id] = index
			batches = append(batches, PhotoBackgroundBatch{ID: id})
		}
		batches[index].HasNotice = batches[index].HasNotice || row.HasNotice
		if row.Failed {
			batches[index].Failed++
		}
		if row.Pending {
			batches[index].Pending++
		}
		if row.Reviewable {
			batches[index].Photos = append(batches[index].Photos, PhotoBackgroundReview{
				ItemID: row.ItemID, JobID: row.JobID, ItemName: row.ItemName, OriginalURL: row.OriginalUrl, CutoutURL: row.CutoutUrl,
			})
		}
	}
	visible := batches[:0]
	for _, batch := range batches {
		if batch.Pending > 0 || batch.HasNotice || len(batch.Photos) > 0 {
			visible = append(visible, batch)
		}
	}
	return visible, nil
}

func (s *ItemService) TakePhotoBackgroundNotice(ctx context.Context, batchID uuid.UUID) (bool, error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return false, ErrItemNotFound
	}
	count, err := s.queries.TakePhotoBackgroundNotice(ctx, db.TakePhotoBackgroundNoticeParams{UserID: user.UserID, BatchID: batchID.String()})
	if err != nil {
		return false, fmt.Errorf("failed to acknowledge background removal completion: %w", err)
	}
	return count > 0, nil
}

func (s *ItemService) KeepPhotoBackground(ctx context.Context, jobID uuid.UUID) error {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return ErrItemNotFound
	}
	n, err := s.queries.MarkPhotoBackgroundReviewed(ctx, db.MarkPhotoBackgroundReviewedParams{JobID: jobID, UserID: user.UserID})
	if err != nil {
		return fmt.Errorf("failed to mark cut-out as kept: %w", err)
	}
	if n == 0 {
		return ErrItemNotFound
	}
	return nil
}

func (s *ItemService) UndoBulkPhotoBackgrounds(ctx context.Context, batchID uuid.UUID) (int, error) {
	batches, err := s.PhotoBackgroundBatches(ctx)
	if err != nil {
		return 0, err
	}
	for _, batch := range batches {
		if batch.ID != batchID {
			continue
		}
		if batch.Pending > 0 {
			return 0, ErrPhotoBackgroundQueued
		}
		if len(batch.Photos) == 0 {
			return 0, ErrItemNotFound
		}
		undone := 0
		for _, photo := range batch.Photos {
			err := s.UndoPhotoBackground(ctx, PhotoBackgroundJobInput{ItemID: photo.ItemID, JobID: photo.JobID})
			if errors.Is(err, ErrItemNotFound) {
				continue
			}
			if err != nil {
				return undone, err
			}
			undone++
		}
		return undone, nil
	}
	return 0, ErrItemNotFound
}
