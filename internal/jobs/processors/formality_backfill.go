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

type FormalityBackfillService interface {
	Process(ctx context.Context, jobID uuid.UUID) error
}

type FormalityBackfill struct {
	Svc FormalityBackfillService
}

func (p *FormalityBackfill) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.FormalityBackfillJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal formality backfill payload: %w", err)
	}
	return p.Svc.Process(ctx, payload.JobID)
}

func (d *JobEnqueuer) EnqueueFormalityBackfill(ctx context.Context, input service.EnqueueFormalityBackfillInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.FormalityBackfillJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.FormalityBackfillJob{JobID: jobID},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: 1,
			},
		}
	}})
}
