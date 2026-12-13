package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type TripSuggestService interface {
	ProcessSuggestTripJob(context.Context, uuid.UUID) error
}

type TripSuggest struct{ Svc TripSuggestService }

func (p *TripSuggest) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.TripSuggestJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal trip suggest payload: %w", err)
	}
	return p.Svc.ProcessSuggestTripJob(ctx, payload.JobID)
}

func (d *JobEnqueuer) EnqueueTripSuggest(ctx context.Context, input service.EnqueueTripSuggestInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind:    service.TripSuggestJobKind,
		Payload: jobpayloads.TripSuggestJob{JobID: input.JobID},
		UserID:  input.UserID.String(),
		// A failed draft stops polling; the retry button enqueues a new job.
		Options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to enqueue trip suggestion: %w", err)
	}
	return result.JobID, nil
}
