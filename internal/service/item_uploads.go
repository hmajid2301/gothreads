package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

func (s ItemUploadStatus) Active() bool {
	switch s {
	case ItemUploadStatusPending, ItemUploadStatusQueued, ItemUploadStatusProcessing, ItemUploadStatusRetrying:
		return true
	default:
		return false
	}
}

type ItemUploadCreatedItem struct {
	ID       uuid.UUID
	Name     string
	Category string
	Brand    string
	ImageURL string
}

type ItemUploadPhoto struct {
	ItemID           uuid.UUID
	ItemName         string
	KeepBackground   bool
	PhotoURL         string
	Cover            bool
	BackgroundKept   bool
	ExistingPhotoURL string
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
	PhotoRetryable bool
	NeedsOperator  bool
	OutfitID       *uuid.UUID
	Status         ItemUploadStatus
	ErrorMessage   string
	CreatedItem    *ItemUploadCreatedItem
	Photo          *ItemUploadPhoto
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
	ListOrdinaryItemUploads(ctx context.Context, input ListOrdinaryItemUploadsInput) ([]JobSnapshot, error)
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

var itemUploadKinds = []string{ItemAnalyzeUploadJobKind, ItemImportLinkJobKind, ItemPhotoJobKind}

type ListOrdinaryItemUploadsInput struct {
	UserID uuid.UUID
	Kinds  []string
	Limit  int32
}

func (s *ItemService) ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]ItemUpload, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := s.uploads.ListOrdinaryItemUploads(ctx, ListOrdinaryItemUploadsInput{UserID: userID, Kinds: itemUploadKinds, Limit: limit})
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
	if !slices.Contains(itemUploadKinds, row.Kind) {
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
	Replaces       uuid.UUID
}

func (s *ItemService) queueAnalyzeUpload(ctx context.Context, input queueAnalyzeUploadInput) (ItemUpload, error) {
	userID, file := input.UserID, input.File
	media := imageprocessing.DetectMedia(file.ImageData)
	sourceImageKey := ItemImageKey(userID, media.Extension)
	payload, err := jobpayloads.MarshalAnalyzeUploadState(jobpayloads.AnalyzeUploadState{
		BatchID: input.BatchID.String(), SourceFilename: file.Filename,
		SourceImageKey: sourceImageKey, SourceContentType: media.ContentType,
		OutfitID: outfitIDString(input.OutfitID), KeepBackground: input.KeepBackground, CategoryHint: input.CategoryHint,
	})
	if err != nil {
		return ItemUpload{}, err
	}
	job := CreateJobInput{UserID: userID, Kind: ItemAnalyzeUploadJobKind, Label: file.Filename, Payload: payload}
	if err := s.photos.UploadImage(ctx, userID, file.ImageData, sourceImageKey, media.ContentType); err != nil {
		s.logger.ErrorContext(ctx, "failed to upload source image", "source_image_key", sourceImageKey, "error", err)
		if input.Replaces != uuid.Nil {
			return ItemUpload{}, fmt.Errorf("failed to store replacement photo: %w", err)
		}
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
		Replaces:          input.Replaces,
	})
	if err != nil {
		if errors.Is(err, ErrJobDispatchCommitUnknown) {
			return ItemUpload{}, err
		}
		_ = s.photos.DeleteImage(ctx, sourceImageKey)
		if input.Replaces != uuid.Nil {
			return ItemUpload{}, err
		}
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

	switch row.Kind {
	case ItemPhotoJobKind:
		state, err := jobpayloads.UnmarshalItemPhotoState(row.Payload)
		if err != nil {
			state = jobpayloads.ItemPhotoState{}
		}
		upload.SourceFilename = firstNonEmpty(state.SourceFilename, row.Label)
		upload.BatchID = parseUUIDOrNil(state.BackgroundBatchID)
		upload.RetriedAs = state.RetriedAs != ""
		upload.PhotoRetryable = row.PhotoRetryable
		upload.FailReason = ImportFailReason(state.FailReason)
		result := itemPhotoResult(row.Result)
		upload.Photo = &ItemUploadPhoto{
			ItemID: parseUUIDOrNil(state.ItemID), ItemName: state.ItemName, KeepBackground: state.KeepBackground,
			PhotoURL: result.PhotoURL, Cover: result.Cover, BackgroundKept: result.BackgroundKept, ExistingPhotoURL: state.ExistingPhotoURL,
		}
		return upload
	case ItemImportLinkJobKind:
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
	default:
		p, err := jobpayloads.UnmarshalAnalyzeUploadState(row.Payload)
		if err != nil {
			p = jobpayloads.AnalyzeUploadState{}
		}
		upload.BatchID = parseUUIDOrNil(p.BatchID)
		upload.SourceFilename = firstNonEmpty(p.SourceFilename, row.Label)
		upload.RetriedAs = p.RetriedAs != ""
		upload.PhotoRetryable = row.PhotoRetryable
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

func itemPhotoResult(raw []byte) jobpayloads.ItemPhotoResult {
	var result jobpayloads.ItemPhotoResult
	if len(raw) == 0 || json.Unmarshal(raw, &result) != nil {
		return jobpayloads.ItemPhotoResult{}
	}
	return result
}

func parseUUIDOrNil(raw string) uuid.UUID {
	parsed, err := uuid.FromString(raw)
	if err != nil {
		return uuid.Nil
	}
	return parsed
}

type RetryUploadInput struct {
	UserID, JobID uuid.UUID
}

func (s *ItemService) RetryUpload(ctx context.Context, input RetryUploadInput) (ItemUpload, error) {
	job, err := s.retryableJob(ctx, input.UserID, input.JobID)
	if err != nil {
		return ItemUpload{}, err
	}
	if job.Kind == ItemPhotoJobKind {
		return s.retryItemPhoto(ctx, job)
	}
	state, err := jobpayloads.UnmarshalAnalyzeUploadState(job.Payload)
	if err != nil {
		return ItemUpload{}, err
	}
	if state.SourceImageKey == "" {
		return ItemUpload{}, ErrUploadPhotoGone
	}
	payload, err := jobpayloads.MarshalAnalyzeUploadState(jobpayloads.AnalyzeUploadState{
		BatchID: state.BatchID, SourceFilename: state.SourceFilename, SourceImageKey: state.SourceImageKey,
		SourceContentType: state.SourceContentType, OutfitID: state.OutfitID,
		KeepBackground: state.KeepBackground, CategoryHint: state.CategoryHint,
	})
	if err != nil {
		return ItemUpload{}, err
	}
	outfitID, err := parseOptionalUUID(state.OutfitID)
	if err != nil {
		return ItemUpload{}, err
	}
	queued, err := s.jobs.EnqueueAnalyzeUpload(ctx, EnqueueAnalyzeUploadInput{
		Job:            CreateJobInput{UserID: input.UserID, Kind: ItemAnalyzeUploadJobKind, Label: job.Label, Payload: payload},
		SourceImageKey: state.SourceImageKey, SourceContentType: state.SourceContentType, SourceFilename: state.SourceFilename,
		KeepBackground: state.KeepBackground, OutfitID: outfitID, CategoryHint: state.CategoryHint,
		Replaces: job.ID, AdoptSource: true,
	})
	return s.retriedUpload(ctx, retriedUploadInput{job: job, queued: queued, err: err})
}

func (s *ItemService) retryItemPhoto(ctx context.Context, job JobSnapshot) (ItemUpload, error) {
	state, err := jobpayloads.UnmarshalItemPhotoState(job.Payload)
	if err != nil {
		return ItemUpload{}, err
	}
	if state.SourceImageKey == "" {
		return ItemUpload{}, ErrUploadPhotoGone
	}
	itemID, err := uuid.FromString(state.ItemID)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to parse item photo item id: %w", err)
	}
	payload, err := jobpayloads.MarshalItemPhotoState(jobpayloads.ItemPhotoState{
		ItemID: state.ItemID, ItemName: state.ItemName, SourceFilename: state.SourceFilename, SourceImageKey: state.SourceImageKey,
		SourceContentType: state.SourceContentType, KeepBackground: state.KeepBackground, MakeCover: state.MakeCover,
	})
	if err != nil {
		return ItemUpload{}, err
	}
	queued, err := s.jobs.EnqueueItemPhoto(ctx, EnqueueItemPhotoInput{
		Job:    CreateJobInput{UserID: job.UserID, Kind: ItemPhotoJobKind, Label: job.Label, Payload: payload},
		ItemID: itemID, SourceImageKey: state.SourceImageKey, KeepBackground: state.KeepBackground, MakeCover: state.MakeCover,
		Replaces: job.ID, AdoptSource: true,
	})
	return s.retriedUpload(ctx, retriedUploadInput{job: job, queued: queued, err: err})
}

type retriedUploadInput struct {
	job, queued JobSnapshot
	err         error
}

func (s *ItemService) retriedUpload(ctx context.Context, input retriedUploadInput) (ItemUpload, error) {
	err := input.err
	if errors.Is(err, ErrUploadPhotoGone) {
		if _, recheck := s.retryableJob(ctx, input.job.UserID, input.job.ID); errors.Is(recheck, ErrUploadNotRetryable) {
			err = recheck
		}
	}
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to retry upload %s: %w", input.job.ID, err)
	}
	return itemUploadFromSnapshot(input.queued), nil
}

type ReuploadPhotoInput struct {
	UserID, JobID uuid.UUID
	File          UploadFileInput
}

func (s *ItemService) ReuploadPhoto(ctx context.Context, input ReuploadPhotoInput) (ItemUpload, error) {
	job, err := s.retryableJob(ctx, input.UserID, input.JobID)
	if err != nil {
		return ItemUpload{}, err
	}
	if job.Kind == ItemPhotoJobKind {
		state, err := jobpayloads.UnmarshalItemPhotoState(job.Payload)
		if err != nil {
			return ItemUpload{}, err
		}
		upload, err := s.queueItemPhoto(ctx, queueItemPhotoInput{userID: input.UserID, file: input.File, state: state, replaces: job.ID})
		if err != nil {
			return ItemUpload{}, fmt.Errorf("failed to replace upload %s: %w", job.ID, err)
		}
		return upload, nil
	}
	state, err := jobpayloads.UnmarshalAnalyzeUploadState(job.Payload)
	if err != nil {
		return ItemUpload{}, err
	}
	outfitID, err := parseOptionalUUID(state.OutfitID)
	if err != nil {
		return ItemUpload{}, err
	}
	upload, err := s.queueAnalyzeUpload(ctx, queueAnalyzeUploadInput{
		UserID: input.UserID, BatchID: parseUUIDOrNil(state.BatchID), File: input.File,
		KeepBackground: state.KeepBackground, OutfitID: outfitID, CategoryHint: state.CategoryHint,
		Replaces: job.ID,
	})
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to replace upload %s: %w", job.ID, err)
	}
	return upload, nil
}

func (s *ItemService) retryableJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error) {
	job, err := s.uploads.GetJob(ctx, userID, jobID)
	if err != nil {
		return JobSnapshot{}, fmt.Errorf("failed to get upload job %s: %w", jobID, err)
	}
	if job.Kind != ItemAnalyzeUploadJobKind && job.Kind != ItemPhotoJobKind {
		return JobSnapshot{}, fmt.Errorf("failed to find upload job %s: %w", jobID, ErrNotFound)
	}
	var retry struct {
		RetriedAs        string `json:"retried_as"`
		ExistingPhotoURL string `json:"existing_photo_url"`
	}
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &retry); err != nil {
			return JobSnapshot{}, fmt.Errorf("failed to read upload job %s payload: %w", jobID, err)
		}
	}
	if job.NeedsOperator || (job.Status != JobStatusFailed && job.Status != JobStatusNeedsHelp) || retry.RetriedAs != "" || retry.ExistingPhotoURL != "" {
		return JobSnapshot{}, ErrUploadNotRetryable
	}
	if job.UserID == uuid.Nil {
		job.UserID = userID
	}
	return job, nil
}
