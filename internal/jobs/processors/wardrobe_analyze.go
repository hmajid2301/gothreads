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

type WardrobeAnalyzeService interface {
	ProcessWardrobeAnalysisJob(ctx context.Context, jobID uuid.UUID) error
}

type WardrobeAnalyze struct {
	Svc WardrobeAnalyzeService
}

func (p *WardrobeAnalyze) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.WardrobeAnalyzeJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal wardrobe analyze payload: %w", err)
	}
	return p.Svc.ProcessWardrobeAnalysisJob(ctx, payload.JobID)
}

func (d *JobEnqueuer) EnqueueWardrobeAnalyze(ctx context.Context, input service.EnqueueWardrobeAnalyzeInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.WardrobeAnalyzeJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.WardrobeAnalyzeJob{JobID: jobID},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: 1,
			},
		}
	}})
}
