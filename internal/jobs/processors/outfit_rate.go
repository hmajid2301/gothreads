package processors

import (
	"context"
	"encoding/json"
	"fmt"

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

func (d *JobEnqueuer) EnqueueOutfitRate(ctx context.Context, input service.EnqueueOutfitRateInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.OutfitRateJobKind,
		Payload: jobpayloads.OutfitRateJob{
			JobID:   input.JobID,
			ItemIDs: input.ItemIDs,
		},
		UserID: input.UserID.String(),
		Options: storequeue.EnqueueOptions{
			Queue:       "ai",
			MaxAttempts: 3,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to enqueue outfit rate: %w", err)
	}
	return result.JobID, nil
}
