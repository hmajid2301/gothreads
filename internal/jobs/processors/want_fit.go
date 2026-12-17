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

type WantFitService interface {
	ProcessWantFitJob(ctx context.Context, jobID, wantID uuid.UUID) error
}

type WantFit struct {
	Svc WantFitService
}

func (p *WantFit) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.WantFitJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal want fit payload: %w", err)
	}
	return p.Svc.ProcessWantFitJob(ctx, payload.JobID, payload.WantID)
}

func (d *JobEnqueuer) EnqueueWantFit(ctx context.Context, input service.EnqueueWantFitInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.WantFitJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.WantFitJob{JobID: jobID, WantID: input.WantID},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: 1,
			},
		}
	}})
}
