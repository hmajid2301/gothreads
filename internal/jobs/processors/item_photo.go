package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

type ItemPhotoService interface {
	ProcessItemPhoto(ctx context.Context, input service.ProcessItemPhotoInput) (service.ItemPhoto, error)
}

type ItemPhoto struct {
	Svc ItemPhotoService
}

func (p *ItemPhoto) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.ItemPhotoJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal item photo payload: %w", err)
	}

	_, err := p.Svc.ProcessItemPhoto(ctx, service.ProcessItemPhotoInput{
		JobID:          payload.JobID,
		ItemID:         payload.ItemID,
		SourceImageKey: payload.SourceImageKey,
		KeepBackground: payload.KeepBackground,
		MakeCover:      payload.MakeCover,
	})
	return riverOutcome(err)
}

func (d *JobEnqueuer) EnqueueItemPhoto(ctx context.Context, input service.EnqueueItemPhotoInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.ItemPhotoJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, replaces: input.Replaces, notRetryable: service.ErrUploadNotRetryable, inTx: func(q *db.Queries, jobID uuid.UUID) error {
		if input.ExistingPhotoURL != "" {
			if _, err := q.LockItemForPhoto(ctx, input.ItemID); err != nil {
				return fmt.Errorf("failed to lock existing photo item: %w", err)
			}
			source, err := q.HasPhotoBackgroundSource(ctx, db.HasPhotoBackgroundSourceParams{
				UserID: input.Job.UserID, ItemID: input.ItemID, SourceUrl: input.ExistingPhotoURL,
			})
			if err != nil {
				return fmt.Errorf("failed to check photo background source: %w", err)
			}
			if !source {
				return service.ErrItemNotFound
			}
			active, err := q.HasActivePhotoBackgroundJob(ctx, db.HasActivePhotoBackgroundJobParams{
				UserID: input.Job.UserID, NewJobID: jobID, ItemID: input.ItemID.String(), SourceUrl: input.ExistingPhotoURL,
			})
			if err != nil {
				return fmt.Errorf("failed to check active removal jobs: %w", err)
			}
			if active {
				return service.ErrPhotoBackgroundQueued
			}
			return nil
		}
		if input.AdoptSource {
			return appstore.AdoptUploadOriginalForRetry(ctx, q, appstore.AdoptUploadOriginalInput{
				Key: input.SourceImageKey, OldJobID: input.Replaces, NewJobID: jobID,
			})
		}
		return appstore.RecordUploadOriginal(ctx, q, input.SourceImageKey, jobID)
	}, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.ItemPhotoJob{
				JobID:          jobID,
				ItemID:         input.ItemID,
				SourceImageKey: input.SourceImageKey,
				KeepBackground: input.KeepBackground,
				MakeCover:      input.MakeCover,
			},
			DedupKey: fmt.Sprintf("%s:%s", jobID, input.SourceImageKey),
			Options: storequeue.EnqueueOptions{
				Queue:         "ai",
				MaxAttempts:   5,
				UniqueByQueue: true,
			},
		}
	}})
}
