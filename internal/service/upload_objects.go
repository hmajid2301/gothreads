package service

import (
	"context"
	"errors"

	"github.com/gofrs/uuid/v5"
)

type UploadObjectState string

const (
	UploadObjectAdopted          UploadObjectState = "adopted"
	UploadObjectClaimedForDelete UploadObjectState = "claimed_for_delete"
)

type UploadObjectRecorder interface {
	RecordUploadCandidate(ctx context.Context, jobID uuid.UUID, key string) error
	ReleaseUploadCandidate(ctx context.Context, key string) error
}

func releaseUploadCandidate(ctx context.Context, objects UploadObjectRecorder, key string) error {
	if key == "" {
		return nil
	}
	return objects.ReleaseUploadCandidate(ctx, key)
}

var (
	ErrUploadNotRetryable = errors.New("upload cannot be retried")
	ErrUploadPhotoGone    = errors.New("upload photo is no longer kept")
)
