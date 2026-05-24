package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/store/db"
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

type UploadFileInput struct {
	Filename  string
	ImageData []byte
}

type UploadAndAnalyzeManyInput struct {
	Files []UploadFileInput
}

type UploadAndAnalyzeManyResult struct {
	BatchID uuid.UUID
	Uploads []ItemUpload
}

type ItemUploadStore interface {
	CreateJob(ctx context.Context, params db.CreateJobParams) (db.Job, error)
	SetJobQueued(ctx context.Context, params db.SetJobQueuedParams) (db.Job, error)
	MarkJobProcessing(ctx context.Context, jobID uuid.UUID) (db.Job, error)
	MarkJobCompleted(ctx context.Context, params db.MarkJobCompletedParams) (db.Job, error)
	MarkJobFailed(ctx context.Context, params db.MarkJobFailedParams) (db.Job, error)
	ListRecentJobsByKind(ctx context.Context, params db.ListRecentJobsByKindParams) ([]db.ListRecentJobsByKindRow, error)
}

func (s *ItemService) UploadAndAnalyzeMany(ctx context.Context, userID uuid.UUID, input UploadAndAnalyzeManyInput) (UploadAndAnalyzeManyResult, error) {
	if len(input.Files) == 0 {
		return UploadAndAnalyzeManyResult{}, fmt.Errorf("failed to validate upload batch: at least one file is required")
	}

	batchID := uuid.Must(uuid.NewV7())
	uploads := make([]ItemUpload, 0, len(input.Files))
	for _, file := range input.Files {
		upload, err := s.queueAnalyzeUpload(ctx, userID, batchID, file)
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

	rows, err := s.uploads.ListRecentJobsByKind(ctx, db.ListRecentJobsByKindParams{
		UserID: userID,
		Kind:   ItemAnalyzeUploadJobKind,
		Limit:  limit,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list item uploads: %w", err)
	}

	uploads := make([]ItemUpload, len(rows))
	for i, row := range rows {
		uploads[i] = toItemUploadFromJob(row)
	}

	return uploads, nil
}

func (s *ItemService) queueAnalyzeUpload(ctx context.Context, userID uuid.UUID, batchID uuid.UUID, file UploadFileInput) (ItemUpload, error) {
	payload, err := json.Marshal(map[string]any{
		"batch_id":            batchID.String(),
		"source_filename":     file.Filename,
		"source_image_key":    "",
		"source_content_type": "",
	})
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to marshal upload job payload: %w", err)
	}

	jobRow, err := s.uploads.CreateJob(ctx, db.CreateJobParams{
		UserID:  userID,
		Kind:    ItemAnalyzeUploadJobKind,
		Label:   file.Filename,
		Status:  db.JobStatusPending,
		Payload: payload,
	})
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to create upload job: %w", err)
	}

	detectedCT := http.DetectContentType(file.ImageData[:min(512, len(file.ImageData))])
	ext := extensionFromContentType(detectedCT)
	sourceImageKey := fmt.Sprintf("items/%s/%s%s", userID.String(), uuid.Must(uuid.NewV7()).String(), ext)

	if err := s.photos.UploadImage(ctx, userID, file.ImageData, sourceImageKey, detectedCT); err != nil {
		return s.failItemUpload(ctx, jobRow.ID, fmt.Sprintf("failed to upload source image: %v", err))
	}

	jobID, err := s.jobs.EnqueueAnalyzeUpload(ctx, EnqueueAnalyzeUploadInput{
		UserID:            userID,
		JobID:             jobRow.ID,
		SourceImageKey:    sourceImageKey,
		SourceContentType: detectedCT,
		SourceFilename:    file.Filename,
	})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, sourceImageKey)
		return s.failItemUpload(ctx, jobRow.ID, fmt.Sprintf("failed to enqueue analyze upload job: %v", err))
	}

	_, err = s.uploads.SetJobQueued(ctx, db.SetJobQueuedParams{
		ID:         jobRow.ID,
		RiverJobID: pgtype.Int8{Int64: jobID, Valid: true},
	})
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to update queued upload job %s: %w", jobRow.ID.String(), err)
	}

	updatedPayload, _ := json.Marshal(map[string]any{
		"batch_id":            batchID.String(),
		"source_filename":     file.Filename,
		"source_image_key":    sourceImageKey,
		"source_content_type": detectedCT,
	})
	jobRow.Payload = updatedPayload
	jobRow.Status = db.JobStatusQueued
	jobRow.RiverJobID = pgtype.Int8{Int64: jobID, Valid: true}

	return toItemUploadFromJobRow(jobRow), nil
}

func (s *ItemService) failItemUpload(ctx context.Context, jobID uuid.UUID, message string) (ItemUpload, error) {
	failedRow, err := s.uploads.MarkJobFailed(ctx, db.MarkJobFailedParams{
		ID:           jobID,
		ErrorMessage: pgtype.Text{String: message, Valid: message != ""},
	})
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to update failed upload job %s: %w", jobID.String(), err)
	}

	return toItemUploadFromJobRow(failedRow), nil
}

type analyzeUploadJobPayload struct {
	BatchID           string `json:"batch_id"`
	SourceFilename    string `json:"source_filename"`
	SourceImageKey    string `json:"source_image_key"`
	SourceContentType string `json:"source_content_type"`
}

func toItemUploadFromJob(row db.ListRecentJobsByKindRow) ItemUpload {
	var p analyzeUploadJobPayload
	_ = json.Unmarshal(row.Payload, &p)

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
		ErrorMessage:   row.ErrorMessage.String,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}

	if row.ResourceID.Valid {
		upload.CreatedItem = &ItemUploadCreatedItem{
			ID:       row.ResourceID.UUID,
			Name:     row.ItemName.String,
			Category: row.ItemCategory.String,
			Brand:    row.ItemBrand.String,
			ImageURL: row.ItemImageUrl.String,
		}
	}

	return upload
}

func toItemUploadFromJobRow(row db.Job) ItemUpload {
	var p analyzeUploadJobPayload
	_ = json.Unmarshal(row.Payload, &p)

	batchID := uuid.Nil
	if p.BatchID != "" {
		if parsed, err := uuid.FromString(p.BatchID); err == nil {
			batchID = parsed
		}
	}

	return ItemUpload{
		ID:             row.ID,
		BatchID:        batchID,
		SourceFilename: firstNonEmpty(p.SourceFilename, row.Label),
		Status:         ItemUploadStatus(row.Status),
		ErrorMessage:   row.ErrorMessage.String,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}
}
