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

func (d *JobEnqueuer) EnqueueWardrobeAnalyze(ctx context.Context, input service.EnqueueWardrobeAnalyzeInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind:    service.WardrobeAnalyzeJobKind,
		Payload: jobpayloads.WardrobeAnalyzeJob{JobID: input.JobID},
		UserID:  input.UserID.String(),
		Options: storequeue.EnqueueOptions{
			Queue: "ai",
			// One attempt: a retry re-runs a slow model call the user can trigger again.
			MaxAttempts: 1,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to enqueue wardrobe analyze: %w", err)
	}
	return result.JobID, nil
}
