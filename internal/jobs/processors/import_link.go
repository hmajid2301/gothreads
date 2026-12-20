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

type ImportLinkService interface {
	ProcessImport(ctx context.Context, input service.ProcessImportInput) (service.Item, error)
}

type ImportLink struct {
	Svc ImportLinkService
}

func (p *ImportLink) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.ImportLinkJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal import link payload: %w", err)
	}

	_, err := p.Svc.ProcessImport(ctx, service.ProcessImportInput{
		JobID:     payload.JobID,
		SourceURL: payload.SourceURL,
		PageHTML:  payload.PageHTML,
		OutfitID:  payload.OutfitID,
	})
	return riverOutcome(err)
}

func (d *JobEnqueuer) EnqueueImportLink(ctx context.Context, input service.EnqueueImportLinkInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.ItemImportLinkJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, replaces: input.Replaces, notRetryable: service.ErrImportNotRetryable, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.ImportLinkJob{
				JobID:     jobID,
				SourceURL: input.SourceURL,
				PageHTML:  input.PageHTML,
				OutfitID:  input.OutfitID,
			},
			DedupKey: service.ImportLinkDedupKey(jobID, input.SourceURL),
			Options: storequeue.EnqueueOptions{
				Queue:         "default",
				MaxAttempts:   3,
				UniqueByQueue: true,
			},
		}
	}})
}
