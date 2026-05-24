package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type OutfitRate struct {
	Svc *service.OutfitService
}

func (p *OutfitRate) Process(ctx context.Context, raw json.RawMessage) error {
	var payload service.OutfitRatePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal outfit rate payload: %w", err)
	}

	if err := p.Svc.ProcessRateOutfitJob(ctx, payload); err != nil {
		return err
	}

	return nil
}

func (d *ItemJobEnqueuer) EnqueueOutfitRate(ctx context.Context, input service.EnqueueOutfitRateInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.OutfitRateJobKind,
		Payload: service.OutfitRatePayload{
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
