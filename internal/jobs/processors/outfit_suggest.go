package processors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"

	"gothreads/internal/clock"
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

	ctx = clock.WithLocation(ctx, clock.Resolve(payload.Timezone))
	day, _ := time.Parse(time.DateOnly, payload.Day)
	if err := p.Svc.ProcessSuggestOutfitJob(ctx, service.ProcessSuggestOutfitJobInput{
		JobID: payload.JobID,
		Request: service.SuggestOutfitRequest{
			Tags:        payload.AllTags(),
			KeepItemIDs: payload.KeepItemIDs,
			Category:    payload.Category,
			Brief:       payload.Brief,
			Context:     payload.Context,
			Weather:     payload.Weather,
			Season:      payload.Season,
			OnlyItemIDs: payload.OnlyItemIDs,
			Day:         day,
		},
	}); err != nil {
		if errors.Is(err, service.ErrEmptySuggestion) {
			return river.JobCancel(err)
		}
		return err
	}

	return nil
}

func (d *JobEnqueuer) EnqueueOutfitSuggest(ctx context.Context, input service.EnqueueOutfitSuggestInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.OutfitSuggestJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.OutfitSuggestJob{
				JobID:             jobID,
				Tags:              input.Tags,
				KeepItemIDs:       input.KeepItemIDs,
				Category:          input.Category,
				Brief:             input.Brief,
				Timezone:          clock.Location(ctx).String(),
				OutfitSuggestTrip: input.Trip,
			},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: 3,
			},
		}
	}})
}
