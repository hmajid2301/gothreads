package service

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/store/db"
)

const (
	JobStatusPending    = "pending"
	JobStatusQueued     = "queued"
	JobStatusProcessing = "processing"
	JobStatusCompleted  = "completed"
	JobStatusFailed     = "failed"
)

type jobLifecycleStore interface {
	CreateJob(ctx context.Context, params db.CreateJobParams) (db.Job, error)
	SetJobQueued(ctx context.Context, params db.SetJobQueuedParams) (db.Job, error)
	MarkJobProcessing(ctx context.Context, jobID uuid.UUID) (db.Job, error)
	MarkJobCompleted(ctx context.Context, params db.MarkJobCompletedParams) (db.Job, error)
	MarkJobFailed(ctx context.Context, params db.MarkJobFailedParams) (db.Job, error)
	ListRecentJobsByKind(ctx context.Context, params db.ListRecentJobsByKindParams) ([]db.ListRecentJobsByKindRow, error)
}

type jobWorkflow struct {
	store jobLifecycleStore
}

type jobSnapshot struct {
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

func newJobWorkflow(store jobLifecycleStore) jobWorkflow {
	return jobWorkflow{store: store}
}

func (w jobWorkflow) createPending(ctx context.Context, userID uuid.UUID, kind string, label string, payload []byte) (jobSnapshot, error) {
	job, err := w.store.CreateJob(ctx, db.CreateJobParams{
		UserID:  userID,
		Kind:    kind,
		Label:   label,
		Status:  db.JobStatusPending,
		Payload: payload,
	})
	if err != nil {
		return jobSnapshot{}, err
	}

	return snapshotFromJob(job), nil
}

func (w jobWorkflow) markQueued(ctx context.Context, jobID uuid.UUID, riverJobID int64) (jobSnapshot, error) {
	job, err := w.store.SetJobQueued(ctx, db.SetJobQueuedParams{
		ID:         jobID,
		RiverJobID: toPtr(riverJobID),
	})
	if err != nil {
		return jobSnapshot{}, err
	}

	return snapshotFromJob(job), nil
}

func (w jobWorkflow) markProcessing(ctx context.Context, jobID uuid.UUID) error {
	_, err := w.store.MarkJobProcessing(ctx, jobID)
	return err
}

func (w jobWorkflow) markFailed(ctx context.Context, jobID uuid.UUID, message string) (jobSnapshot, error) {
	job, err := w.store.MarkJobFailed(ctx, db.MarkJobFailedParams{
		ID:           jobID,
		ErrorMessage: toPtr(message),
	})
	if err != nil {
		return jobSnapshot{}, err
	}

	return snapshotFromJob(job), nil
}

func (w jobWorkflow) markCompleted(ctx context.Context, jobID uuid.UUID, result []byte, resourceType string, resourceID uuid.UUID) error {
	params := db.MarkJobCompletedParams{
		ID:           jobID,
		Result:       result,
		ResourceType: nil,
		ResourceID:   uuid.NullUUID{},
	}
	if resourceType != "" {
		params.ResourceType = toPtr(resourceType)
	}
	if resourceID != uuid.Nil {
		params.ResourceID = uuid.NullUUID{UUID: resourceID, Valid: true}
	}

	_, err := w.store.MarkJobCompleted(ctx, params)
	return err
}

func (w jobWorkflow) listRecentByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]jobSnapshot, error) {
	rows, err := w.store.ListRecentJobsByKind(ctx, db.ListRecentJobsByKindParams{UserID: userID, Kind: kind, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("failed to list jobs by kind %q: %w", kind, err)
	}

	out := make([]jobSnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, snapshotFromRecentJobRow(row))
	}

	return out, nil
}

func snapshotFromJob(job db.Job) jobSnapshot {
	return jobSnapshot{
		ID:           job.ID,
		UserID:       job.UserID,
		Kind:         job.Kind,
		Label:        job.Label,
		Status:       string(job.Status),
		RiverJobID:   ptrToInt64(job.RiverJobID),
		HasRiverJob:  job.RiverJobID != nil,
		Payload:      job.Payload,
		Result:       job.Result,
		ErrorMessage: ptrToString(job.ErrorMessage),
		ResourceID:   job.ResourceID.UUID,
		HasResource:  job.ResourceID.Valid,
		CreatedAt:    timeFromTimestamptz(job.CreatedAt),
		UpdatedAt:    timeFromTimestamptz(job.UpdatedAt),
	}
}

func snapshotFromRecentJobRow(row db.ListRecentJobsByKindRow) jobSnapshot {
	return jobSnapshot{
		ID:           row.ID,
		UserID:       row.UserID,
		Kind:         row.Kind,
		Label:        row.Label,
		Status:       string(row.Status),
		RiverJobID:   ptrToInt64(row.RiverJobID),
		HasRiverJob:  row.RiverJobID != nil,
		Payload:      row.Payload,
		Result:       row.Result,
		ErrorMessage: ptrToString(row.ErrorMessage),
		ResourceID:   row.ResourceID.UUID,
		HasResource:  row.ResourceID.Valid,
		CreatedAt:    timeFromTimestamptz(row.CreatedAt),
		UpdatedAt:    timeFromTimestamptz(row.UpdatedAt),
		ItemName:     ptrToString(row.ItemName),
		ItemCategory: ptrToString(row.ItemCategory),
		ItemBrand:    ptrToString(row.ItemBrand),
		ItemImageURL: ptrToString(row.ItemImageUrl),
	}
}
