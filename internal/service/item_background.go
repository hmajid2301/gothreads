package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
)

var (
	ErrPhotoBackgroundUnavailable = errors.New("photo does not have a removable background")
	ErrPhotoBackgroundQueued      = errors.New("background removal is already queued")
)

const itemPhotoProxyPrefix = "/images/"

type QueuePhotoBackgroundInput struct {
	ItemID, PhotoID, BatchID uuid.UUID
	ExpectedURL              string
}

type QueuedPhotoBackground struct {
	JobID     uuid.UUID
	SourceURL string
}

type PhotoBackgroundJobInput struct {
	ItemID, JobID uuid.UUID
}

type UndoPhotoBackgroundInput struct {
	ItemID, ReviewJobID    uuid.UUID
	OriginalURL, CutoutURL string
}

func CanRemovePhotoBackground(url string, luminance *float32) bool {
	key, local := strings.CutPrefix(url, itemPhotoProxyPrefix)
	return local && key != "" && luminance == nil
}

func (s *ItemService) QueuePhotoBackground(ctx context.Context, in QueuePhotoBackgroundInput) (QueuedPhotoBackground, error) {
	user := identity.GetFromContext(ctx)
	item, err := s.GetItem(ctx, in.ItemID)
	if err != nil {
		return QueuedPhotoBackground{}, err
	}
	if !user.IsAuthenticated || item.UserID != user.UserID {
		return QueuedPhotoBackground{}, ErrItemNotFound
	}
	url, luminance := item.ImageURL, item.ImageLuminance
	if in.PhotoID != uuid.Nil {
		url = ""
		for _, photo := range item.Photos {
			if photo.ID == in.PhotoID {
				url, luminance = photo.ImageURL, photo.Luminance
				break
			}
		}
	}
	if url == "" || (in.ExpectedURL != "" && in.ExpectedURL != url) {
		return QueuedPhotoBackground{}, ErrItemNotFound
	}
	if !CanRemovePhotoBackground(url, luminance) {
		return QueuedPhotoBackground{}, ErrPhotoBackgroundUnavailable
	}
	pending, err := s.CountPendingItemPhotos(ctx, user.UserID, item.ID)
	if err != nil {
		return QueuedPhotoBackground{}, err
	}
	if PhotoRoom(item, pending) <= 0 {
		return QueuedPhotoBackground{}, ErrItemPhotoLimit
	}
	key := strings.TrimPrefix(url, itemPhotoProxyPrefix)
	var batch string
	if in.BatchID != uuid.Nil {
		batch = in.BatchID.String()
	}
	payload, err := jobpayloads.MarshalItemPhotoState(jobpayloads.ItemPhotoState{
		ItemID: item.ID.String(), ItemName: item.Name, SourceImageKey: key, ExistingPhotoURL: url, BackgroundBatchID: batch,
	})
	if err != nil {
		return QueuedPhotoBackground{}, err
	}
	job, err := s.jobs.EnqueueItemPhoto(ctx, EnqueueItemPhotoInput{
		Job:    CreateJobInput{UserID: user.UserID, Kind: ItemPhotoJobKind, Label: "Remove background", Payload: payload},
		ItemID: item.ID, SourceImageKey: key, ExistingPhotoURL: url, LowPriority: batch != "",
	})
	if err != nil {
		return QueuedPhotoBackground{}, fmt.Errorf("failed to queue photo background removal: %w", err)
	}
	return QueuedPhotoBackground{JobID: job.ID, SourceURL: url}, nil
}

func (s *ItemService) PendingPhotoBackground(ctx context.Context, itemID uuid.UUID) (QueuedPhotoBackground, error) {
	user := identity.GetFromContext(ctx)
	rows, err := s.uploads.ListRecentJobsByKinds(ctx, user.UserID, []string{ItemPhotoJobKind}, pendingItemPhotoScan)
	if err != nil {
		return QueuedPhotoBackground{}, fmt.Errorf("failed to list pending background removals: %w", err)
	}
	for _, row := range rows {
		if !ItemUploadStatus(row.Status).Active() || row.NeedsOperator {
			continue
		}
		state, err := jobpayloads.UnmarshalItemPhotoState(row.Payload)
		if err == nil && state.ItemID == itemID.String() && state.ExistingPhotoURL != "" && state.BackgroundBatchID == "" {
			return QueuedPhotoBackground{JobID: row.ID, SourceURL: state.ExistingPhotoURL}, nil
		}
	}
	return QueuedPhotoBackground{}, nil
}

func (s *ItemService) GetPhotoBackgroundJob(ctx context.Context, in PhotoBackgroundJobInput) (ItemUpload, error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return ItemUpload{}, ErrItemNotFound
	}
	job, err := s.GetItemUpload(ctx, user.UserID, in.JobID)
	if errors.Is(err, ErrNotFound) {
		return ItemUpload{}, ErrItemNotFound
	}
	if err != nil {
		return ItemUpload{}, err
	}
	if job.Photo == nil || job.Photo.ItemID != in.ItemID || job.Photo.ExistingPhotoURL == "" {
		return ItemUpload{}, ErrItemNotFound
	}
	return job, nil
}

func (s *ItemService) UndoPhotoBackground(ctx context.Context, in PhotoBackgroundJobInput) error {
	job, err := s.GetPhotoBackgroundJob(ctx, in)
	if err != nil {
		return err
	}
	if job.Status != ItemUploadStatusCompleted || job.Photo.BackgroundKept || job.Photo.PhotoURL == "" {
		return ErrItemNotFound
	}
	undo := UndoPhotoBackgroundInput{ItemID: in.ItemID, OriginalURL: job.Photo.ExistingPhotoURL, CutoutURL: job.Photo.PhotoURL}
	if job.BatchID != uuid.Nil {
		undo.ReviewJobID = in.JobID
	}
	changedCover, err := s.transactions.UndoPhotoBackground(ctx, undo)
	if err != nil {
		return err
	}
	if changedCover {
		s.queueEmbed(ctx, in.ItemID)
	}
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)
	return nil
}
