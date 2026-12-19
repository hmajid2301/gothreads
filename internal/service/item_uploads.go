package service

import (
	"context"
	"errors"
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
	ItemUploadStatusRetrying   ItemUploadStatus = "retrying"
	ItemUploadStatusNeedsHelp  ItemUploadStatus = "needs_help"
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
	Kind           string
	BatchID        uuid.UUID
	SourceFilename string
	SourceURL      string
	Stage          ImportStage
	RetriedAs      bool
	Pasted         bool
	FailReason     ImportFailReason
	PhotoMissing   bool
	NeedsOperator  bool
	OutfitID       *uuid.UUID
	Status         ItemUploadStatus
	ErrorMessage   string
	CreatedItem    *ItemUploadCreatedItem
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ItemUploadStore interface {
	jobLifecycleStore
	uploadOutcomeStore
	GetJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error)
	GetItemJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error)
	UpdateJobPayload(ctx context.Context, jobID uuid.UUID, payload []byte) error
	ListRecentJobsByKinds(ctx context.Context, userID uuid.UUID, kinds []string, limit int32) ([]JobSnapshot, error)
}

type UploadFileInput struct {
	Filename  string
	ImageData []byte
}

type UploadAndAnalyzeManyInput struct {
	Files          []UploadFileInput
	KeepBackground bool
	OutfitID       *uuid.UUID
	CategoryHint   string
}

type UploadAndAnalyzeManyResult struct {
	BatchID uuid.UUID
	Uploads []ItemUpload
}

func (s *ItemService) UploadAndAnalyzeMany(ctx context.Context, userID uuid.UUID, input UploadAndAnalyzeManyInput) (UploadAndAnalyzeManyResult, error) {
	if len(input.Files) == 0 {
		return UploadAndAnalyzeManyResult{}, fmt.Errorf("failed to validate upload batch: at least one file is required")
	}

	if input.OutfitID != nil {
		if s.outfits == nil {
			return UploadAndAnalyzeManyResult{}, ErrOutfitNotFound
		}
		exists, err := s.outfits.OutfitExists(ctx, *input.OutfitID)
		if err != nil {
			return UploadAndAnalyzeManyResult{}, fmt.Errorf("failed to check upload outfit %s: %w", input.OutfitID, err)
		}
		if !exists {
			return UploadAndAnalyzeManyResult{}, ErrOutfitNotFound
		}
	}

	batchID := uuid.Must(uuid.NewV7())
	uploads := make([]ItemUpload, 0, len(input.Files))
	for _, file := range input.Files {
		upload, err := s.queueAnalyzeUpload(ctx, queueAnalyzeUploadInput{
			UserID: userID, BatchID: batchID, File: file, KeepBackground: input.KeepBackground, OutfitID: input.OutfitID, CategoryHint: input.CategoryHint,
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

	rows, err := s.uploads.ListRecentJobsByKinds(ctx, userID, []string{ItemAnalyzeUploadJobKind, ItemImportLinkJobKind}, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list item uploads: %w", err)
	}

	uploads := make([]ItemUpload, len(rows))
	for i, row := range rows {
		uploads[i] = itemUploadFromSnapshot(row)
	}

	return uploads, nil
}

func (s *ItemService) GetItemUpload(ctx context.Context, userID, jobID uuid.UUID) (ItemUpload, error) {
	row, err := s.uploads.GetItemJob(ctx, userID, jobID)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to get item upload %s: %w", jobID, err)
	}
	if row.Kind != ItemAnalyzeUploadJobKind && row.Kind != ItemImportLinkJobKind {
		return ItemUpload{}, fmt.Errorf("failed to find item upload %s: %w", jobID, ErrNotFound)
	}
	return itemUploadFromSnapshot(row), nil
}

type queueAnalyzeUploadInput struct {
	UserID         uuid.UUID
	BatchID        uuid.UUID
	File           UploadFileInput
	KeepBackground bool
	OutfitID       *uuid.UUID
	CategoryHint   string
}

func (s *ItemService) queueAnalyzeUpload(ctx context.Context, input queueAnalyzeUploadInput) (ItemUpload, error) {
	userID, file := input.UserID, input.File
	media := imageprocessing.DetectMedia(file.ImageData)
	sourceImageKey := fmt.Sprintf("items/%s/%s%s", userID, uuid.Must(uuid.NewV7()), media.Extension)
	payload, err := jobpayloads.MarshalAnalyzeUploadState(jobpayloads.AnalyzeUploadState{
		BatchID: input.BatchID.String(), SourceFilename: file.Filename,
		SourceImageKey: sourceImageKey, SourceContentType: media.ContentType,
		OutfitID: outfitIDString(input.OutfitID),
	})
	if err != nil {
		return ItemUpload{}, err
	}
	job := CreateJobInput{UserID: userID, Kind: ItemAnalyzeUploadJobKind, Label: file.Filename, Payload: payload}
	if err := s.photos.UploadImage(ctx, userID, file.ImageData, sourceImageKey, media.ContentType); err != nil {
		s.logger.ErrorContext(ctx, "failed to upload source image", "source_image_key", sourceImageKey, "error", err)
		return failedUpload(ctx, s.uploads, failedUploadInput{job: job, message: uploadFailedStore})
	}

	queued, err := s.jobs.EnqueueAnalyzeUpload(ctx, EnqueueAnalyzeUploadInput{
		Job:               job,
		SourceImageKey:    sourceImageKey,
		SourceContentType: media.ContentType,
		SourceFilename:    file.Filename,
		KeepBackground:    input.KeepBackground,
		OutfitID:          input.OutfitID,
		CategoryHint:      input.CategoryHint,
	})
	if err != nil {
		if errors.Is(err, ErrJobDispatchCommitUnknown) {
			return ItemUpload{}, err
		}
		_ = s.photos.DeleteImage(ctx, sourceImageKey)
		s.logger.ErrorContext(ctx, "failed to enqueue analyze upload job", "source_image_key", sourceImageKey, "error", err)
		return failedUpload(ctx, s.uploads, failedUploadInput{job: job, message: uploadFailedQueue})
	}
	return itemUploadFromSnapshot(queued), nil
}

func itemUploadFromSnapshot(row JobSnapshot) ItemUpload {
	upload := ItemUpload{
		ID:            row.ID,
		Kind:          row.Kind,
		Status:        ItemUploadStatus(row.Status),
		ErrorMessage:  row.ErrorMessage,
		NeedsOperator: row.NeedsOperator,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}

	if row.Kind == ItemImportLinkJobKind {
		p, err := jobpayloads.UnmarshalImportLinkState(row.Payload)
		if err != nil {
			p = jobpayloads.ImportLinkState{}
		}
		upload.BatchID = parseUUIDOrNil(p.BatchID)
		upload.SourceURL = firstNonEmpty(p.SourceURL, row.Label)
		upload.Stage = ImportStage(p.Stage)
		upload.RetriedAs = p.RetriedAs != ""
		upload.Pasted = p.Pasted
		upload.FailReason = ImportFailReason(p.FailReason)
		upload.PhotoMissing = p.PhotoMissing
		if id, err := parseOptionalUUID(p.OutfitID); err == nil {
			upload.OutfitID = id
		}
	} else {
		p, err := jobpayloads.UnmarshalAnalyzeUploadState(row.Payload)
		if err != nil {
			p = jobpayloads.AnalyzeUploadState{}
		}
		upload.BatchID = parseUUIDOrNil(p.BatchID)
		upload.SourceFilename = firstNonEmpty(p.SourceFilename, row.Label)
		if id, err := parseOptionalUUID(p.OutfitID); err == nil {
			upload.OutfitID = id
		}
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

func parseUUIDOrNil(raw string) uuid.UUID {
	parsed, err := uuid.FromString(raw)
	if err != nil {
		return uuid.Nil
	}
	return parsed
}
