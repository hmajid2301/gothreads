package processors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/riverqueue/river"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type OutfitSuggestService interface {
	ProcessSuggestOutfitJob(ctx context.Context, input service.ProcessSuggestOutfitJobInput) error
}

type OutfitSuggest struct {
	Svc OutfitSuggestService
}

func (p *OutfitSuggest) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.OutfitSuggestJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal outfit suggest payload: %w", err)
	}

	if err := p.Svc.ProcessSuggestOutfitJob(ctx, service.ProcessSuggestOutfitJobInput{
		JobID: payload.JobID,
		Tags:  payload.AllTags(),
	}); err != nil {
		if errors.Is(err, service.ErrEmptySuggestion) {
			return river.JobCancel(err)
		}
		return err
	}

	return nil
}

func (d *JobEnqueuer) EnqueueOutfitSuggest(ctx context.Context, input service.EnqueueOutfitSuggestInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.OutfitSuggestJobKind,
		Payload: jobpayloads.OutfitSuggestJob{
			JobID: input.JobID,
			Tags:  input.Tags,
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
