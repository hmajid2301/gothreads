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
	var importErr *service.ImportFailedError
	if errors.As(err, &importErr) {
		// The user has to act (retry or paste the page source); River retries would just repeat the failure.
		return river.JobCancel(err)
	}
	return err
}

func (d *JobEnqueuer) EnqueueImportLink(ctx context.Context, input service.EnqueueImportLinkInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.ItemImportLinkJobKind,
		Payload: jobpayloads.ImportLinkJob{
			JobID:     input.JobID,
			SourceURL: input.SourceURL,
			PageHTML:  input.PageHTML,
			OutfitID:  input.OutfitID,
		},
		UserID:   input.UserID.String(),
		DedupKey: service.ImportLinkDedupKey(input.JobID, input.SourceURL),
		Options: storequeue.EnqueueOptions{
			Queue:         "default",
			MaxAttempts:   3,
			UniqueByQueue: true,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to enqueue import link: %w", err)
	}

	return result.JobID, nil
}
