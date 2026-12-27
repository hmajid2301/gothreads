package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"
)

const (
	JobStatusPending    = "pending"
	JobStatusQueued     = "queued"
	JobStatusProcessing = "processing"
	JobStatusCompleted  = "completed"
	JobStatusFailed     = "failed"
	JobStatusCancelled  = "cancelled"
)

var (
	ErrJobDispatchCommitUnknown = errors.New("job dispatch commit outcome is unknown")
	ErrJobAlreadyCompleted      = errors.New("job already completed")
	ErrJobCancelled             = errors.New("job cancelled")
)

func aiJobCancelled(ctx context.Context, err error) bool {
	return errors.Is(err, ErrJobCancelled) || errors.Is(context.Cause(ctx), river.ErrJobCancelledRemotely)
}

func aiJobCancellationResult(err error) error {
	if errors.Is(err, ErrJobCancelled) {
		return ErrJobCancelled
	}
	return nil
}

type CreateJobInput struct {
	UserID           uuid.UUID
	Kind             string
	Label            string
	Status           string
	Payload          []byte
	ErrorMessage     string
	ResourceType     string
	FailureConfirmed bool
	ResourceID       uuid.UUID
}

type MarkJobCompletedInput struct {
	ID           uuid.UUID
	Result       []byte
	ResourceType string
	ResourceID   uuid.UUID
}

type JobSnapshot struct {
	ID             uuid.UUID
	UserID         uuid.UUID
	Kind           string
	Label          string
	Status         string
	RiverJobID     int64
	HasRiverJob    bool
	Payload        []byte
	Result         []byte
	ErrorMessage   string
	ResourceType   string
	ResourceID     uuid.UUID
	HasResource    bool
	NeedsOperator  bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ItemName       string
	ItemCategory   string
	ItemBrand      string
	ItemImageURL   string
	PhotoRetryable bool
}

type jobLifecycleStore interface {
	CreateJob(ctx context.Context, input CreateJobInput) (JobSnapshot, error)
	MarkJobProcessing(ctx context.Context, jobID uuid.UUID) error
	MarkJobCompleted(ctx context.Context, input MarkJobCompletedInput) error
	MarkJobFailed(ctx context.Context, jobID uuid.UUID, message string) (JobSnapshot, error)
	ListRecentJobsByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]JobSnapshot, error)
}

type jobWorkflow struct {
	store jobLifecycleStore
}

func newJobWorkflow(store jobLifecycleStore) jobWorkflow {
	return jobWorkflow{store: store}
}

func failedUpload(ctx context.Context, jobs jobLifecycleStore, input failedUploadInput) (ItemUpload, error) {
	job := input.job
	job.Status = JobStatusFailed
	job.ErrorMessage = input.message
	job.FailureConfirmed = true
	row, err := jobs.CreateJob(ctx, job)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to record failed upload: %w", err)
	}
	return itemUploadFromSnapshot(row), nil
}

type failedUploadInput struct {
	job     CreateJobInput
	message string
}

func (w jobWorkflow) markProcessing(ctx context.Context, jobID uuid.UUID) error {
	return w.store.MarkJobProcessing(ctx, jobID)
}

func (w jobWorkflow) markFailed(ctx context.Context, jobID uuid.UUID, message string) (JobSnapshot, error) {
	return w.store.MarkJobFailed(ctx, jobID, message)
}

func (w jobWorkflow) markCompleted(ctx context.Context, jobID uuid.UUID, result []byte, resourceType string, resourceID uuid.UUID) error {
	return w.store.MarkJobCompleted(ctx, MarkJobCompletedInput{
		ID:           jobID,
		Result:       result,
		ResourceType: resourceType,
		ResourceID:   resourceID,
	})
}

func (w jobWorkflow) listRecentByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]JobSnapshot, error) {
	rows, err := w.store.ListRecentJobsByKind(ctx, userID, kind, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list jobs by kind %q: %w", kind, err)
	}
	return rows, nil
}
