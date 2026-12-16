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

type BuyCheckService interface {
	Process(ctx context.Context, jobID, wantID uuid.UUID) error
}

type BuyCheck struct {
	Svc BuyCheckService
}

func (p *BuyCheck) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.BuyCheckJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal buy check payload: %w", err)
	}
	return p.Svc.Process(ctx, payload.JobID, payload.WantID)
}

func (d *JobEnqueuer) EnqueueBuyCheck(ctx context.Context, input service.EnqueueBuyCheckInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.BuyCheckJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.BuyCheckJob{JobID: jobID, WantID: input.WantID},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: 1,
			},
		}
	}})
}
