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

type ItemFitService interface {
	ProcessItemFitJob(ctx context.Context, jobID, checkID uuid.UUID) error
}

type ItemFit struct {
	Svc ItemFitService
}

func (p *ItemFit) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.ItemFitJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal item fit payload: %w", err)
	}
	return p.Svc.ProcessItemFitJob(ctx, payload.JobID, payload.CheckID)
}

func (d *JobEnqueuer) EnqueueItemFit(ctx context.Context, input service.EnqueueItemFitInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.ItemFitJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.ItemFitJob{JobID: jobID, CheckID: input.CheckID},
			Options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1},
		}
	}})
}
