package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/db"
)

const MaxItemPhotos = 8

var ErrItemPhotoLimit = errors.New("item photo limit reached")

type ItemPhoto struct {
	ID        uuid.UUID
	ImageURL  string
	CreatedAt time.Time
	Luminance *float32
}

type CreateItemPhotoParams struct {
	ItemID    uuid.UUID
	ImageURL  string
	UploadKey string
	MaxPhotos int
}

const (
	ItemPhotoJobKind     = "item.photo"
	pendingItemPhotoScan = 50
)

var errItemPhotoItemGone = errors.New("item photo item deleted")

const (
	itemPhotoFailedLimit   = "This item already has the maximum number of photos."
	itemPhotoFailedDeleted = "This item was deleted."
)

const (
	ItemPhotoFailLimit       ImportFailReason = "limit"
	ItemPhotoFailItemDeleted ImportFailReason = "item_deleted"
)

type AddItemPhotoInput struct {
	UserID         uuid.UUID
	ItemID         uuid.UUID
	Filename       string
	ImageData      []byte
	KeepBackground bool
	MakeCover      bool
}

type EnqueueItemPhotoInput struct {
	Job              CreateJobInput
	ItemID           uuid.UUID
	SourceImageKey   string
	KeepBackground   bool
	MakeCover        bool
	Replaces         uuid.UUID
	AdoptSource      bool
	ExistingPhotoURL string
	LowPriority      bool
}

type ProcessItemPhotoInput struct {
	JobID          uuid.UUID
	ItemID         uuid.UUID
	SourceImageKey string
	KeepBackground bool
	MakeCover      bool
}

type CompleteItemPhotoJobInput struct {
	JobID, UserID, ItemID uuid.UUID
	UploadKey             string
	MakeCover             bool
	BackgroundKept        bool
	PhotoLuminance        *float32
	PhotoSwatch           string
	ExistingPhotoURL      string
	MaxPhotos             int
}

type CompleteItemPhotoJobResult struct {
	Photo       ItemPhoto
	BecameCover bool
}

func (s *ItemService) AddItemPhoto(ctx context.Context, input AddItemPhotoInput) (ItemUpload, error) {
	item, err := s.GetItem(ctx, input.ItemID)
	if err != nil {
		return ItemUpload{}, err
	}
	if len(item.Photos) >= MaxItemPhotos {
		return ItemUpload{}, ErrItemPhotoLimit
	}
	pending, err := s.CountPendingItemPhotos(ctx, input.UserID, input.ItemID)
	if err != nil {
		return ItemUpload{}, err
	}
	if PhotoRoom(item, pending) <= 0 {
		return ItemUpload{}, ErrItemPhotoLimit
	}
	return s.queueItemPhoto(ctx, queueItemPhotoInput{
		userID: input.UserID, file: UploadFileInput{Filename: input.Filename, ImageData: input.ImageData},
		state: jobpayloads.ItemPhotoState{
			ItemID: item.ID.String(), ItemName: item.Name, KeepBackground: input.KeepBackground, MakeCover: input.MakeCover,
		},
	})
}

type queueItemPhotoInput struct {
	userID   uuid.UUID
	file     UploadFileInput
	state    jobpayloads.ItemPhotoState
	replaces uuid.UUID
}

func (s *ItemService) queueItemPhoto(ctx context.Context, input queueItemPhotoInput) (ItemUpload, error) {
	itemID, err := uuid.FromString(input.state.ItemID)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to parse item photo item id: %w", err)
	}
	if err := imageprocessing.CheckDimensions(input.file.ImageData, imageprocessing.MaxUploadPixels); err != nil {
		return ItemUpload{}, fmt.Errorf("failed to check item photo: %w", err)
	}
	media := imageprocessing.DetectMedia(input.file.ImageData)
	state := input.state
	state.SourceFilename = input.file.Filename
	state.SourceImageKey = ItemImageKey(input.userID, media.Extension)
	state.SourceContentType = media.ContentType
	state.RetriedAs = ""
	state.FailReason = ""
	payload, err := jobpayloads.MarshalItemPhotoState(state)
	if err != nil {
		return ItemUpload{}, err
	}
	job := CreateJobInput{UserID: input.userID, Kind: ItemPhotoJobKind, Label: input.file.Filename, Payload: payload}

	if err := s.photos.UploadImage(ctx, input.userID, input.file.ImageData, state.SourceImageKey, media.ContentType); err != nil {
		s.logger.ErrorContext(ctx, "failed to upload item photo original", "source_image_key", state.SourceImageKey, "error", err)
		if input.replaces != uuid.Nil {
			return ItemUpload{}, fmt.Errorf("failed to store replacement photo: %w", err)
		}
		return failedUpload(ctx, s.uploads, failedUploadInput{job: job, message: uploadFailedStore})
	}

	queued, err := s.jobs.EnqueueItemPhoto(ctx, EnqueueItemPhotoInput{
		Job: job, ItemID: itemID, SourceImageKey: state.SourceImageKey,
		KeepBackground: state.KeepBackground, MakeCover: state.MakeCover, Replaces: input.replaces,
	})
	if err != nil {
		if errors.Is(err, ErrJobDispatchCommitUnknown) {
			return ItemUpload{}, err
		}
		_ = s.photos.DeleteImage(ctx, state.SourceImageKey)
		if input.replaces != uuid.Nil || errors.Is(err, ErrItemPhotoLimit) || errors.Is(err, ErrItemNotFound) {
			return ItemUpload{}, err
		}
		s.logger.ErrorContext(ctx, "failed to enqueue item photo job", "source_image_key", state.SourceImageKey, "error", err)
		return failedUpload(ctx, s.uploads, failedUploadInput{job: job, message: uploadFailedQueue})
	}
	return itemUploadFromSnapshot(queued), nil
}

func (s *ItemService) ProcessItemPhoto(ctx context.Context, input ProcessItemPhotoInput) (_ ItemPhoto, retErr error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return ItemPhoto{}, errors.New("failed to get authenticated job user from context")
	}
	job, err := s.uploads.GetJob(ctx, user.UserID, input.JobID)
	if err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to get item photo job: %w", err)
	}
	if job.Status == JobStatusCompleted {
		return ItemPhoto{}, nil
	}
	state, err := jobpayloads.UnmarshalItemPhotoState(job.Payload)
	if err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to read item photo job: %w: %w", ErrJobPermanent, err)
	}
	if err := newJobWorkflow(s.uploads).markProcessing(ctx, input.JobID); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrJobAlreadyCompleted) {
			return ItemPhoto{}, nil
		}
		return ItemPhoto{}, fmt.Errorf("failed to mark job %s as processing: %w", input.JobID, err)
	}

	defer func() {
		if retErr == nil {
			return
		}
		retErr = recordUploadFailure(ctx, s.uploads, recordUploadFailureInput{jobID: input.JobID, err: retErr, message: itemPhotoFailureMessage(retErr)})
		s.recordItemPhotoFailReason(ctx, input.JobID, retErr)
	}()

	source, _, err := s.photos.GetImage(ctx, input.SourceImageKey)
	if err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to get item photo original %q: %w", input.SourceImageKey, err)
	}
	oriented, err := imageprocessing.ProcessImage(source)
	if err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to process item photo: %w: %w: %w", ErrJobPermanent, errUploadUnreadable, err)
	}

	final, err := s.uploadFinalAnalyzedImage(ctx, finalImageInput{
		userID: user.UserID, photoItemID: input.ItemID, image: oriented, keepBackground: input.KeepBackground, itemEdit: true,
		requireCutout: state.ExistingPhotoURL != "",
	})
	if err != nil {
		return ItemPhoto{}, err
	}

	result, err := s.transactions.CompleteItemPhotoJob(ctx, CompleteItemPhotoJobInput{
		JobID: input.JobID, UserID: user.UserID, ItemID: input.ItemID, UploadKey: final.key, MakeCover: input.MakeCover, MaxPhotos: MaxItemPhotos,
		BackgroundKept: final.backgroundKept, PhotoLuminance: final.luminance, PhotoSwatch: final.swatch, ExistingPhotoURL: state.ExistingPhotoURL,
	})
	switch {
	case errors.Is(err, ErrItemPhotoLimit):
		return ItemPhoto{}, fmt.Errorf("failed to save item photo: %w: %w", ErrJobPermanent, err)
	case errors.Is(err, ErrItemNotFound):
		return ItemPhoto{}, fmt.Errorf("failed to save item photo: %w: %w: %w", ErrJobPermanent, errItemPhotoItemGone, err)
	case err != nil:
		return ItemPhoto{}, fmt.Errorf("failed to save item photo: %w", err)
	}
	if result.BecameCover {
		s.queueEmbed(ctx, input.ItemID)
		purgeOGCards(ctx, s.logger, s.ogCards, user.UserID)
	}
	return result.Photo, nil
}

func PhotoRoom(item Item, pending int) int {
	return MaxItemPhotos - len(item.Photos) - pending
}

func (s *ItemService) CountPendingItemPhotos(ctx context.Context, userID, itemID uuid.UUID) (int, error) {
	rows, err := s.uploads.ListRecentJobsByKinds(ctx, userID, []string{ItemPhotoJobKind}, pendingItemPhotoScan)
	if err != nil {
		return 0, fmt.Errorf("failed to list item photo jobs: %w", err)
	}
	pending := 0
	for _, row := range rows {
		upload := itemUploadFromSnapshot(row)
		if upload.Photo.ItemID == itemID && upload.Status.Active() && !upload.NeedsOperator {
			pending++
		}
	}
	return pending, nil
}

func (s *ItemService) recordItemPhotoFailReason(ctx context.Context, jobID uuid.UUID, err error) {
	var reason ImportFailReason
	switch {
	case errors.Is(err, ErrItemPhotoLimit):
		reason = ItemPhotoFailLimit
	case errors.Is(err, errItemPhotoItemGone):
		reason = ItemPhotoFailItemDeleted
	default:
		return
	}
	patch, marshalErr := json.Marshal(map[string]ImportFailReason{"fail_reason": reason})
	if marshalErr != nil {
		s.logger.ErrorContext(ctx, "failed to marshal item photo fail reason", "job_id", jobID, "error", marshalErr)
		return
	}
	if updateErr := s.uploads.UpdateJobPayload(ctx, jobID, patch); updateErr != nil {
		s.logger.ErrorContext(ctx, "failed to record item photo fail reason", "job_id", jobID, "error", updateErr)
	}
}

func itemPhotoFailureMessage(err error) string {
	switch {
	case errors.Is(err, ErrItemPhotoLimit):
		return itemPhotoFailedLimit
	case errors.Is(err, errItemPhotoItemGone):
		return itemPhotoFailedDeleted
	default:
		return uploadFailureMessage(err)
	}
}

type DeleteItemPhotoInput struct {
	ItemID, PhotoID uuid.UUID
}

func (s *ItemService) DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) error {
	if err := s.transactions.DeleteItemPhoto(ctx, DeleteItemPhotoInput{ItemID: itemID, PhotoID: photoID}); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrItemNotFound
		}
		return fmt.Errorf("failed to delete item photo: %w", err)
	}
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)
	return nil
}

func (s *ItemService) SetItemPhotoAsCover(ctx context.Context, itemID, photoID uuid.UUID) error {
	if _, err := s.queries.SwapItemPhotoWithCover(ctx, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}); err != nil {
		if isRowNotFound(err) {
			return ErrItemNotFound
		}
		return fmt.Errorf("failed to set item photo as cover: %w", err)
	}
	s.queueEmbed(ctx, itemID)
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)
	return nil
}
