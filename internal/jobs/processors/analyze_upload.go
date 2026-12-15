package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type AnalyzeUploadService interface {
	ProcessAnalyzeUpload(ctx context.Context, input service.ProcessAnalyzeUploadInput) (service.ProcessAnalyzeUploadResult, error)
}

type AnalyzeUpload struct {
	Svc AnalyzeUploadService
}

func (p *AnalyzeUpload) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.AnalyzeUploadJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal analyze upload payload: %w", err)
	}

	_, err := p.Svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
		JobID:             payload.JobID,
		SourceImageKey:    payload.SourceImageKey,
		SourceContentType: payload.SourceContentType,
		SourceFilename:    payload.SourceFilename,
		KeepBackground:    payload.KeepBackground,
		OutfitID:          payload.OutfitID,
	})
	return err
}

type JobEnqueuer struct {
	store *storequeue.Store
}

func NewJobEnqueuer(store *storequeue.Store) *JobEnqueuer {
	return &JobEnqueuer{store: store}
}

func (d *JobEnqueuer) EnqueueAnalyzeUpload(ctx context.Context, input service.EnqueueAnalyzeUploadInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.ItemAnalyzeUploadJobKind,
		Payload: jobpayloads.AnalyzeUploadJob{
			JobID:             input.JobID,
			SourceImageKey:    input.SourceImageKey,
			SourceContentType: input.SourceContentType,
			SourceFilename:    input.SourceFilename,
			KeepBackground:    input.KeepBackground,
			OutfitID:          input.OutfitID,
		},
		UserID:   input.UserID.String(),
		DedupKey: input.SourceImageKey,
		Options: storequeue.EnqueueOptions{
			Queue:         "ai",
			MaxAttempts:   5,
			UniqueByQueue: true,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to enqueue analyze upload: %w", err)
	}

	return result.JobID, nil
}
