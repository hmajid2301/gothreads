package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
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
	return p.Svc.ProcessSuggestTripJob(clock.WithLocation(ctx, clock.Resolve(payload.Timezone)), payload.JobID)
}

func (d *JobEnqueuer) EnqueueTripSuggest(ctx context.Context, input service.EnqueueTripSuggestInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.TripSuggestJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.TripSuggestJob{JobID: jobID, Timezone: clock.Location(ctx).String()},
			// A failed draft stops polling; the retry button enqueues a new job.
			Options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1},
		}
	}})
}
