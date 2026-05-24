package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/store/db"
)

const (
	OutfitSuggestJobKind = "outfit.suggest"
	OutfitRateJobKind    = "outfit.rate"
)

type OutfitJobStore interface {
	CreateJob(ctx context.Context, params db.CreateJobParams) (db.Job, error)
	SetJobQueued(ctx context.Context, params db.SetJobQueuedParams) (db.Job, error)
	MarkJobProcessing(ctx context.Context, jobID uuid.UUID) (db.Job, error)
	MarkJobCompleted(ctx context.Context, params db.MarkJobCompletedParams) (db.Job, error)
	MarkJobFailed(ctx context.Context, params db.MarkJobFailedParams) (db.Job, error)
	ListRecentJobsByKind(ctx context.Context, params db.ListRecentJobsByKindParams) ([]db.ListRecentJobsByKindRow, error)
}

type OutfitJobDispatcher interface {
	EnqueueOutfitSuggest(ctx context.Context, input EnqueueOutfitSuggestInput) (int64, error)
	EnqueueOutfitRate(ctx context.Context, input EnqueueOutfitRateInput) (int64, error)
}

type EnqueueOutfitSuggestInput struct {
	UserID   uuid.UUID
	JobID    uuid.UUID
	Occasion string
}

type EnqueueOutfitRateInput struct {
	UserID  uuid.UUID
	JobID   uuid.UUID
	ItemIDs []uuid.UUID
}

type OutfitSuggestPayload struct {
	JobID    uuid.UUID `json:"job_id"`
	Occasion string    `json:"occasion"`
}

type OutfitRatePayload struct {
	JobID   uuid.UUID   `json:"job_id"`
	ItemIDs []uuid.UUID `json:"item_ids"`
}

func (s *OutfitService) EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, occasion string) (uuid.UUID, error) {
	payload, err := json.Marshal(map[string]any{"occasion": occasion})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal suggest payload: %w", err)
	}

	jobRow, err := s.jobs.CreateJob(ctx, db.CreateJobParams{
		UserID:  userID,
		Kind:    OutfitSuggestJobKind,
		Label:   occasion,
		Status:  db.JobStatusPending,
		Payload: payload,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create suggest job: %w", err)
	}

	riverJobID, err := s.dispatcher.EnqueueOutfitSuggest(ctx, EnqueueOutfitSuggestInput{UserID: userID, JobID: jobRow.ID, Occasion: occasion})
	if err != nil {
		_, _ = s.jobs.MarkJobFailed(ctx, db.MarkJobFailedParams{ID: jobRow.ID, ErrorMessage: pgtype.Text{String: err.Error(), Valid: true}})
		return uuid.Nil, fmt.Errorf("failed to enqueue suggest job: %w", err)
	}

	if _, err := s.jobs.SetJobQueued(ctx, db.SetJobQueuedParams{ID: jobRow.ID, RiverJobID: pgtype.Int8{Int64: riverJobID, Valid: true}}); err != nil {
		return uuid.Nil, fmt.Errorf("failed to mark suggest job queued: %w", err)
	}

	return jobRow.ID, nil
}

func (s *OutfitService) EnqueueRateOutfit(ctx context.Context, userID uuid.UUID, itemIDs []uuid.UUID) (uuid.UUID, error) {
	payload, err := json.Marshal(map[string]any{"item_ids": itemIDs})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal rate payload: %w", err)
	}

	jobRow, err := s.jobs.CreateJob(ctx, db.CreateJobParams{
		UserID:  userID,
		Kind:    OutfitRateJobKind,
		Label:   "rate",
		Status:  db.JobStatusPending,
		Payload: payload,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create rate job: %w", err)
	}

	riverJobID, err := s.dispatcher.EnqueueOutfitRate(ctx, EnqueueOutfitRateInput{UserID: userID, JobID: jobRow.ID, ItemIDs: itemIDs})
	if err != nil {
		_, _ = s.jobs.MarkJobFailed(ctx, db.MarkJobFailedParams{ID: jobRow.ID, ErrorMessage: pgtype.Text{String: err.Error(), Valid: true}})
		return uuid.Nil, fmt.Errorf("failed to enqueue rate job: %w", err)
	}

	if _, err := s.jobs.SetJobQueued(ctx, db.SetJobQueuedParams{ID: jobRow.ID, RiverJobID: pgtype.Int8{Int64: riverJobID, Valid: true}}); err != nil {
		return uuid.Nil, fmt.Errorf("failed to mark rate job queued: %w", err)
	}

	return jobRow.ID, nil
}

func (s *OutfitService) ProcessSuggestOutfitJob(ctx context.Context, payload OutfitSuggestPayload) (err error) {
	if _, err := s.jobs.MarkJobProcessing(ctx, payload.JobID); err != nil {
		return fmt.Errorf("failed to mark suggest job processing: %w", err)
	}

	defer func() {
		if err == nil {
			return
		}
		_, _ = s.jobs.MarkJobFailed(ctx, db.MarkJobFailedParams{ID: payload.JobID, ErrorMessage: pgtype.Text{String: err.Error(), Valid: true}})
	}()

	// Reuse existing synchronous logic.
	suggestion, err := s.SuggestOutfit(ctx, payload.Occasion)
	if err != nil {
		return err
	}

	resultJSON, err := json.Marshal(suggestion)
	if err != nil {
		return fmt.Errorf("failed to marshal suggestion result: %w", err)
	}

	_, err = s.jobs.MarkJobCompleted(ctx, db.MarkJobCompletedParams{
		ID:           payload.JobID,
		Result:       resultJSON,
		ResourceType: pgtype.Text{},
		ResourceID:   uuid.NullUUID{},
	})
	if err != nil {
		return fmt.Errorf("failed to mark suggest job completed: %w", err)
	}

	return nil
}

func (s *OutfitService) ProcessRateOutfitJob(ctx context.Context, payload OutfitRatePayload) (err error) {
	if _, err := s.jobs.MarkJobProcessing(ctx, payload.JobID); err != nil {
		return fmt.Errorf("failed to mark rate job processing: %w", err)
	}

	defer func() {
		if err == nil {
			return
		}
		_, _ = s.jobs.MarkJobFailed(ctx, db.MarkJobFailedParams{ID: payload.JobID, ErrorMessage: pgtype.Text{String: err.Error(), Valid: true}})
	}()

	rating, err := s.RateOutfit(ctx, payload.ItemIDs)
	if err != nil {
		return err
	}

	resultJSON, err := json.Marshal(rating)
	if err != nil {
		return fmt.Errorf("failed to marshal rating result: %w", err)
	}

	_, err = s.jobs.MarkJobCompleted(ctx, db.MarkJobCompletedParams{
		ID:           payload.JobID,
		Result:       resultJSON,
		ResourceType: pgtype.Text{},
		ResourceID:   uuid.NullUUID{},
	})
	if err != nil {
		return fmt.Errorf("failed to mark rate job completed: %w", err)
	}

	return nil
}
