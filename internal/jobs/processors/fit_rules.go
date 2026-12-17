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

type FitRulesService interface {
	ProcessFitRulesJob(ctx context.Context, in service.FitRulesJobInput) error
}

type FitRules struct {
	Svc FitRulesService
}

func (p *FitRules) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.FitRulesJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal fit rules payload: %w", err)
	}
	return p.Svc.ProcessFitRulesJob(ctx, service.FitRulesJobInput{JobID: payload.JobID, GuideID: payload.GuideID, Category: payload.Category})
}

func (d *JobEnqueuer) EnqueueFitRules(ctx context.Context, input service.EnqueueFitRulesInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.FitRulesJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.FitRulesJob{JobID: jobID, GuideID: input.GuideID, Category: input.Category},
			Options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1},
		}
	}})
}
