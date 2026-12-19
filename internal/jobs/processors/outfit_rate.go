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

type OutfitRateService interface {
	ProcessRateOutfitJob(ctx context.Context, input service.ProcessRateOutfitJobInput) error
}

type OutfitRate struct {
	Svc OutfitRateService
}

func (p *OutfitRate) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.OutfitRateJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal outfit rate payload: %w", err)
	}

	if err := p.Svc.ProcessRateOutfitJob(ctx, service.ProcessRateOutfitJobInput{
		JobID:   payload.JobID,
		ItemIDs: payload.ItemIDs,
	}); err != nil {
		return err
	}

	return nil
}

func (d *JobEnqueuer) EnqueueOutfitRate(ctx context.Context, input service.EnqueueOutfitRateInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.OutfitRateJobKind
	attempts := 3
	if input.Job.ResourceID != uuid.Nil {
		attempts = 1
		input.ItemIDs = nil
	}
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.OutfitRateJob{
				JobID:   jobID,
				ItemIDs: input.ItemIDs,
			},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: attempts,
			},
		}
	}})
}
