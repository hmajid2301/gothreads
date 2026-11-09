package service

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	JobStatusPending    = "pending"
	JobStatusQueued     = "queued"
	JobStatusProcessing = "processing"
	JobStatusCompleted  = "completed"
	JobStatusFailed     = "failed"
)

type CreateJobInput struct {
	UserID  uuid.UUID
	Kind    string
	Label   string
	Status  string
	Payload []byte
}

type MarkJobCompletedInput struct {
	ID           uuid.UUID
	Result       []byte
	ResourceType string
	ResourceID   uuid.UUID
}

type JobSnapshot struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Kind         string
	Label        string
	Status       string
	RiverJobID   int64
	HasRiverJob  bool
	Payload      []byte
	Result       []byte
	ErrorMessage string
	ResourceID   uuid.UUID
	HasResource  bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ItemName     string
	ItemCategory string
	ItemBrand    string
	ItemImageURL string
}

type jobLifecycleStore interface {
	CreateJob(ctx context.Context, input CreateJobInput) (JobSnapshot, error)
	SetJobQueued(ctx context.Context, jobID uuid.UUID, riverJobID int64) (JobSnapshot, error)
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

func (w jobWorkflow) createPending(ctx context.Context, userID uuid.UUID, kind string, label string, payload []byte) (JobSnapshot, error) {
	return w.store.CreateJob(ctx, CreateJobInput{
		UserID:  userID,
		Kind:    kind,
		Label:   label,
		Status:  JobStatusPending,
		Payload: payload,
	})
}

func (w jobWorkflow) markQueued(ctx context.Context, jobID uuid.UUID, riverJobID int64) (JobSnapshot, error) {
	return w.store.SetJobQueued(ctx, jobID, riverJobID)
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
