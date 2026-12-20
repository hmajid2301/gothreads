package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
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
		CategoryHint:      payload.CategoryHint,
	})
	return riverOutcome(err)
}

func (d *JobEnqueuer) EnqueueAnalyzeUpload(ctx context.Context, input service.EnqueueAnalyzeUploadInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.ItemAnalyzeUploadJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, replaces: input.Replaces, notRetryable: service.ErrUploadNotRetryable, inTx: func(q *db.Queries, jobID uuid.UUID) error {
		if input.AdoptSource {
			return appstore.AdoptUploadOriginalForRetry(ctx, q, appstore.AdoptUploadOriginalInput{
				Key: input.SourceImageKey, OldJobID: input.Replaces, NewJobID: jobID,
			})
		}
		return appstore.RecordUploadOriginal(ctx, q, input.SourceImageKey, jobID)
	}, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.AnalyzeUploadJob{
				JobID:             jobID,
				SourceImageKey:    input.SourceImageKey,
				SourceContentType: input.SourceContentType,
				SourceFilename:    input.SourceFilename,
				KeepBackground:    input.KeepBackground,
				OutfitID:          input.OutfitID,
				CategoryHint:      input.CategoryHint,
			},
			DedupKey: analyzeUploadDedupKey(input, jobID),
			Options: storequeue.EnqueueOptions{
				Queue:         "ai",
				MaxAttempts:   5,
				UniqueByQueue: true,
			},
		}
	}})
}

func analyzeUploadDedupKey(input service.EnqueueAnalyzeUploadInput, jobID uuid.UUID) string {
	if input.Replaces == uuid.Nil {
		return input.SourceImageKey
	}
	return fmt.Sprintf("%s:%s", jobID, input.SourceImageKey)
}
