package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type AnalyzeUpload struct {
	Svc *service.ItemService
}

// TODO: generic?
func (p *AnalyzeUpload) Process(ctx context.Context, raw json.RawMessage) error {
	var payload service.AnalyzeUploadPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal analyze upload payload: %w", err)
	}

	_, err := p.Svc.ProcessAnalyzeUpload(ctx, payload)
	return err
}

// TODO: Rename this when job ownership broadens beyond item-specific jobs like analyze-upload.
type ItemJobEnqueuer struct {
	store *storequeue.Store
}

func NewItemJobEnqueuer(store *storequeue.Store) *ItemJobEnqueuer {
	return &ItemJobEnqueuer{store: store}
}

func (d *ItemJobEnqueuer) EnqueueAnalyzeUpload(ctx context.Context, input service.EnqueueAnalyzeUploadInput) (int64, error) {
	result, err := d.store.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.ItemAnalyzeUploadJobKind,
		Payload: service.AnalyzeUploadPayload{
			JobID:             input.JobID,
			SourceImageKey:    input.SourceImageKey,
			SourceContentType: input.SourceContentType,
			SourceFilename:    input.SourceFilename,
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
