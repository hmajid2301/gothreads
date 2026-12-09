package service

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service/imageprocessing"
)

type ItemUploadStatus string

const (
	ItemUploadStatusPending    ItemUploadStatus = "pending"
	ItemUploadStatusQueued     ItemUploadStatus = "queued"
	ItemUploadStatusProcessing ItemUploadStatus = "processing"
	ItemUploadStatusCompleted  ItemUploadStatus = "completed"
	ItemUploadStatusFailed     ItemUploadStatus = "failed"
)

type ItemUploadCreatedItem struct {
	ID       uuid.UUID
	Name     string
	Category string
	Brand    string
	ImageURL string
}

type ItemUpload struct {
	ID             uuid.UUID
	BatchID        uuid.UUID
	SourceFilename string
	Status         ItemUploadStatus
	ErrorMessage   string
	CreatedItem    *ItemUploadCreatedItem
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ItemUploadStore interface {
	jobLifecycleStore
}

type UploadFileInput struct {
	Filename  string
	ImageData []byte
}

type UploadAndAnalyzeManyInput struct {
	Files          []UploadFileInput
	KeepBackground bool
}

type UploadAndAnalyzeManyResult struct {
	BatchID uuid.UUID
	Uploads []ItemUpload
}

func (s *ItemService) UploadAndAnalyzeMany(ctx context.Context, userID uuid.UUID, input UploadAndAnalyzeManyInput) (UploadAndAnalyzeManyResult, error) {
	if len(input.Files) == 0 {
		return UploadAndAnalyzeManyResult{}, fmt.Errorf("failed to validate upload batch: at least one file is required")
	}

	batchID := uuid.Must(uuid.NewV7())
	uploads := make([]ItemUpload, 0, len(input.Files))
	for _, file := range input.Files {
		upload, err := s.queueAnalyzeUpload(ctx, queueAnalyzeUploadInput{
			UserID: userID, BatchID: batchID, File: file, KeepBackground: input.KeepBackground,
		})
		if err != nil {
			return UploadAndAnalyzeManyResult{}, err
		}
		uploads = append(uploads, upload)
	}

	return UploadAndAnalyzeManyResult{BatchID: batchID, Uploads: uploads}, nil
}

func (s *ItemService) ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]ItemUpload, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := newJobWorkflow(s.uploads).listRecentByKind(ctx, userID, ItemAnalyzeUploadJobKind, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list item uploads: %w", err)
	}

	uploads := make([]ItemUpload, len(rows))
	for i, row := range rows {
		uploads[i] = itemUploadFromSnapshot(row)
	}

	return uploads, nil
}

type queueAnalyzeUploadInput struct {
	UserID         uuid.UUID
	BatchID        uuid.UUID
	File           UploadFileInput
	KeepBackground bool
}

func (s *ItemService) queueAnalyzeUpload(ctx context.Context, input queueAnalyzeUploadInput) (ItemUpload, error) {
	userID, batchID, file := input.UserID, input.BatchID, input.File
	payload, err := jobpayloads.MarshalAnalyzeUploadState(jobpayloads.AnalyzeUploadState{
		BatchID:           batchID.String(),
		SourceFilename:    file.Filename,
		SourceImageKey:    "",
		SourceContentType: "",
	})
	if err != nil {
		return ItemUpload{}, err
	}

	workflow := newJobWorkflow(s.uploads)
	jobRow, err := workflow.createPending(ctx, userID, ItemAnalyzeUploadJobKind, file.Filename, payload)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to create upload job: %w", err)
	}

	media := imageprocessing.DetectMedia(file.ImageData)
	sourceImageKey := fmt.Sprintf("items/%s/%s%s", userID.String(), uuid.Must(uuid.NewV7()).String(), media.Extension)

	if err := s.photos.UploadImage(ctx, userID, file.ImageData, sourceImageKey, media.ContentType); err != nil {
		return s.failItemUpload(ctx, jobRow.ID, fmt.Sprintf("failed to upload source image: %v", err))
	}

	jobID, err := s.jobs.EnqueueAnalyzeUpload(ctx, EnqueueAnalyzeUploadInput{
		UserID:            userID,
		JobID:             jobRow.ID,
		SourceImageKey:    sourceImageKey,
		SourceContentType: media.ContentType,
		SourceFilename:    file.Filename,
		KeepBackground:    input.KeepBackground,
	})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, sourceImageKey)
		return s.failItemUpload(ctx, jobRow.ID, fmt.Sprintf("failed to enqueue analyze upload job: %v", err))
	}

	queuedJob, err := workflow.markQueued(ctx, jobRow.ID, jobID)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to update queued upload job %s: %w", jobRow.ID.String(), err)
	}

	updatedPayload, err := jobpayloads.MarshalAnalyzeUploadState(jobpayloads.AnalyzeUploadState{
		BatchID:           batchID.String(),
		SourceFilename:    file.Filename,
		SourceImageKey:    sourceImageKey,
		SourceContentType: media.ContentType,
	})
	if err != nil {
		return ItemUpload{}, err
	}

	queuedJob.Payload = updatedPayload
	return itemUploadFromSnapshot(queuedJob), nil
}

func (s *ItemService) failItemUpload(ctx context.Context, jobID uuid.UUID, message string) (ItemUpload, error) {
	failedRow, err := newJobWorkflow(s.uploads).markFailed(ctx, jobID, message)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to update failed upload job %s: %w", jobID.String(), err)
	}

	return itemUploadFromSnapshot(failedRow), nil
}

func itemUploadFromSnapshot(row JobSnapshot) ItemUpload {
	p, err := jobpayloads.UnmarshalAnalyzeUploadState(row.Payload)
	if err != nil {
		p = jobpayloads.AnalyzeUploadState{}
	}

	batchID := uuid.Nil
	if p.BatchID != "" {
		if parsed, err := uuid.FromString(p.BatchID); err == nil {
			batchID = parsed
		}
	}

	upload := ItemUpload{
		ID:             row.ID,
		BatchID:        batchID,
		SourceFilename: firstNonEmpty(p.SourceFilename, row.Label),
		Status:         ItemUploadStatus(row.Status),
		ErrorMessage:   row.ErrorMessage,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}

	if row.HasResource {
		upload.CreatedItem = &ItemUploadCreatedItem{
			ID:       row.ResourceID,
			Name:     row.ItemName,
			Category: row.ItemCategory,
			Brand:    row.ItemBrand,
			ImageURL: row.ItemImageURL,
		}
	}

	return upload
}
