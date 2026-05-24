package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type OutfitSuggest struct {
	Svc *service.OutfitService
}

func (p *OutfitSuggest) Process(ctx context.Context, raw json.RawMessage) error {
	var payload service.OutfitSuggestPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal outfit suggest payload: %w", err)
	}

	if err := p.Svc.ProcessSuggestOutfitJob(ctx, payload); err != nil {
		return err
	}

	return nil
}

func (d *ItemJobEnqueuer) EnqueueOutfitSuggest(ctx context.Context, input service.EnqueueOutfitSuggestInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.OutfitSuggestJobKind,
		Payload: service.OutfitSuggestPayload{
			JobID:    input.JobID,
			Occasion: input.Occasion,
		},
		UserID: input.UserID.String(),
		Options: storequeue.EnqueueOptions{
			Queue:       "ai",
			MaxAttempts: 3,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to enqueue outfit suggest: %w", err)
	}
	return result.JobID, nil
}
