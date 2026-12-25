package processors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

const (
	EmbedQueue          = "embed"
	embedFailedMessage  = "Couldn't index this photo for visual search."
	itemEmbedResourceID = "item"
)

type ItemEmbedService interface {
	EmbedItem(ctx context.Context, itemID uuid.UUID) error
}

type ItemEmbedJobs interface {
	MarkJobProcessing(ctx context.Context, jobID uuid.UUID) error
	MarkJobCompleted(ctx context.Context, input service.MarkJobCompletedInput) error
	MarkJobFailed(ctx context.Context, jobID uuid.UUID, message string) (service.JobSnapshot, error)
}

type EmbedItem struct {
	Svc  ItemEmbedService
	Jobs ItemEmbedJobs
}

func (p *EmbedItem) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.ItemEmbedJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal item embed payload: %w", err)
	}
	if err := p.Jobs.MarkJobProcessing(ctx, payload.JobID); err != nil {
		if errors.Is(err, service.ErrNotFound) || errors.Is(err, service.ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark item embed processing: %w", err)
	}
	if err := p.Svc.EmbedItem(ctx, payload.ItemID); err != nil {
		statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, _ = p.Jobs.MarkJobFailed(statusCtx, payload.JobID, embedFailedMessage)
		return err
	}
	if err := p.Jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: payload.JobID, ResourceType: itemEmbedResourceID, ResourceID: payload.ItemID}); err != nil {
		return fmt.Errorf("failed to mark item embed completed: %w", err)
	}
	return nil
}

func (d *JobEnqueuer) EnqueueItemEmbed(ctx context.Context, input service.EnqueueItemEmbedInput) error {
	pending, err := db.New(d.pool).HasPendingItemEmbedJob(ctx, input.ItemID)
	if err != nil {
		return fmt.Errorf("failed to check pending item embed job: %w", err)
	}
	if pending {
		return nil
	}
	_, err = d.dispatch(ctx, dispatchInput{
		job: service.CreateJobInput{
			UserID: input.UserID, Kind: service.ItemEmbedJobKind, Payload: []byte("{}"),
			ResourceType: itemEmbedResourceID, ResourceID: input.ItemID,
		},
		args: func(jobID uuid.UUID) storequeue.EnqueueInput {
			return storequeue.EnqueueInput{
				Payload: jobpayloads.ItemEmbedJob{JobID: jobID, ItemID: input.ItemID},
				Options: storequeue.EnqueueOptions{Queue: EmbedQueue, MaxAttempts: 1, Priority: embedPriority(input.Backfill)},
			}
		},
	})
	return err
}

func embedPriority(backfill bool) int {
	if backfill {
		return 4
	}
	return 1
}
