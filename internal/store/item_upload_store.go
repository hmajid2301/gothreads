package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ItemUploadStore struct {
	queries *db.Queries
}

func NewItemUploadStore(queries *db.Queries) *ItemUploadStore {
	return &ItemUploadStore{queries: queries}
}

func (s *ItemUploadStore) CreateJob(ctx context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
	job, err := s.queries.CreateJob(ctx, db.CreateJobParams{
		UserID:           input.UserID,
		Kind:             input.Kind,
		Label:            input.Label,
		Status:           db.JobStatus(input.Status),
		Payload:          input.Payload,
		ErrorMessage:     firstNonEmptyPtr(input.ErrorMessage),
		ResourceType:     firstNonEmptyPtr(input.ResourceType),
		ResourceID:       uuid.NullUUID{UUID: input.ResourceID, Valid: input.ResourceID != uuid.Nil},
		FailureConfirmed: input.FailureConfirmed,
	})
	if err != nil {
		return service.JobSnapshot{}, err
	}
	return snapshotFromJob(job), nil
}

func (s *ItemUploadStore) SetJobQueued(ctx context.Context, jobID uuid.UUID, riverJobID int64) (service.JobSnapshot, error) {
	job, err := s.queries.SetJobQueued(ctx, db.SetJobQueuedParams{
		ID:         jobID,
		RiverJobID: toPtr(riverJobID),
	})
	if err != nil {
		return service.JobSnapshot{}, err
	}
	return snapshotFromJob(job), nil
}

func (s *ItemUploadStore) MarkJobProcessing(ctx context.Context, jobID uuid.UUID) error {
	_, err := s.queries.MarkJobProcessing(ctx, jobID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return mapNotFound(err)
	}
	job, err := s.GetJob(ctx, identity.GetFromContext(ctx).UserID, jobID)
	if err != nil {
		return fmt.Errorf("failed to check job status after processing update: %w", err)
	}
	switch job.Status {
	case service.JobStatusCompleted:
		return service.ErrJobAlreadyCompleted
	case service.JobStatusCancelled:
		return service.ErrJobCancelled
	default:
		return service.ErrNotFound
	}
}

func (s *ItemUploadStore) MarkJobCompleted(ctx context.Context, input service.MarkJobCompletedInput) error {
	params := db.MarkJobCompletedParams{
		ID:           input.ID,
		Result:       input.Result,
		ResourceType: nil,
		ResourceID:   uuid.NullUUID{},
	}
	if input.ResourceType != "" {
		params.ResourceType = toPtr(input.ResourceType)
	}
	if input.ResourceID != uuid.Nil {
		params.ResourceID = uuid.NullUUID{UUID: input.ResourceID, Valid: true}
	}

	_, err := s.queries.MarkJobCompleted(ctx, params)
	return s.checkCancelledTransition(ctx, input.ID, err)
}

func (s *ItemUploadStore) MarkJobFailed(ctx context.Context, jobID uuid.UUID, message string) (service.JobSnapshot, error) {
	job, err := s.queries.MarkJobFailed(ctx, db.MarkJobFailedParams{
		ID:           jobID,
		ErrorMessage: toPtr(message),
	})
	if err != nil {
		return service.JobSnapshot{}, mapNotFound(s.checkCancelledTransition(ctx, jobID, err))
	}
	return snapshotFromJob(job), nil
}

func (s *ItemUploadStore) checkCancelledTransition(ctx context.Context, id uuid.UUID, updateErr error) error {
	if errors.Is(updateErr, pgx.ErrNoRows) {
		job, err := s.GetJob(ctx, identity.GetFromContext(ctx).UserID, id)
		if err == nil && job.Status == service.JobStatusCancelled {
			return service.ErrJobCancelled
		}
	}
	return updateErr
}

func (s *ItemUploadStore) MarkJobOutcome(ctx context.Context, input service.MarkJobOutcomeInput) error {
	_, err := s.queries.MarkJobOutcome(ctx, db.MarkJobOutcomeParams{
		ID:           input.ID,
		Status:       db.JobStatus(input.Status),
		ErrorMessage: firstNonEmptyPtr(input.Message),
	})
	return mapNotFound(err)
}

func (s *ItemUploadStore) ListRecentJobsByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]service.JobSnapshot, error) {
	rows, err := s.queries.ListRecentJobsByKind(ctx, db.ListRecentJobsByKindParams{UserID: userID, Kind: kind, Limit: limit})
	if err != nil {
		return nil, err
	}

	out := make([]service.JobSnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, snapshotFromRecentJobRow(row))
	}
	return out, nil
}

func (s *ItemUploadStore) ListRecentJobsByKinds(ctx context.Context, userID uuid.UUID, kinds []string, limit int32) ([]service.JobSnapshot, error) {
	return s.listRecentJobsByKinds(ctx, db.ListRecentJobsByKindsParams{UserID: userID, Kinds: kinds, RowLimit: limit})
}

func (s *ItemUploadStore) ListOrdinaryItemUploads(ctx context.Context, input service.ListOrdinaryItemUploadsInput) ([]service.JobSnapshot, error) {
	return s.listRecentJobsByKinds(ctx, db.ListRecentJobsByKindsParams{
		UserID: input.UserID, Kinds: input.Kinds, RowLimit: input.Limit, ExcludeBackgroundRemoval: true,
	})
}

func (s *ItemUploadStore) listRecentJobsByKinds(ctx context.Context, input db.ListRecentJobsByKindsParams) ([]service.JobSnapshot, error) {
	rows, err := s.queries.ListRecentJobsByKinds(ctx, input)
	if err != nil {
		return nil, err
	}

	out := make([]service.JobSnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, snapshotFromRecentJobRow(db.ListRecentJobsByKindRow(row)))
	}
	return out, nil
}

func (s *ItemUploadStore) UpdateJobPayload(ctx context.Context, jobID uuid.UUID, payload []byte) error {
	return s.queries.UpdateJobPayload(ctx, db.UpdateJobPayloadParams{ID: jobID, Payload: payload})
}

func (s *ItemUploadStore) ClaimImportRetry(ctx context.Context, jobID, retriedAs uuid.UUID) (bool, error) {
	rows, err := s.queries.ClaimJobRetry(ctx, db.ClaimJobRetryParams{
		ID: jobID, UserID: identity.GetFromContext(ctx).UserID, Kind: service.ItemImportLinkJobKind, RetriedAs: retriedAs.String(),
	})
	if err != nil {
		return false, fmt.Errorf("failed to claim import retry %s: %w", jobID, err)
	}
	return rows == 1, nil
}

func (s *ItemUploadStore) DeleteJob(ctx context.Context, jobID uuid.UUID) error {
	if err := s.queries.DeleteJob(ctx, jobID); err != nil {
		return fmt.Errorf("failed to delete job %s: %w", jobID, err)
	}
	return nil
}

func (s *ItemUploadStore) GetItemJob(ctx context.Context, userID, jobID uuid.UUID) (service.JobSnapshot, error) {
	row, err := s.queries.GetItemJob(ctx, db.GetItemJobParams{ID: jobID, UserID: userID})
	if err != nil {
		return service.JobSnapshot{}, mapNotFound(err)
	}
	return snapshotFromRecentJobRow(db.ListRecentJobsByKindRow(row)), nil
}

func (s *ItemUploadStore) GetJob(ctx context.Context, userID, jobID uuid.UUID) (service.JobSnapshot, error) {
	job, err := s.queries.GetJob(ctx, db.GetJobParams{ID: jobID, UserID: userID})
	if err != nil {
		return service.JobSnapshot{}, mapNotFound(err)
	}
	return snapshotFromJob(job), nil
}

func (s *ItemUploadStore) GetCurrentOutfitRatingAttempt(ctx context.Context, userID, outfitID uuid.UUID) (service.JobSnapshot, error) {
	row, err := s.queries.GetCurrentOutfitRatingAttempt(ctx, db.GetCurrentOutfitRatingAttemptParams{UserID: userID, OutfitID: outfitID})
	if err != nil {
		return service.JobSnapshot{}, mapNotFound(err)
	}
	attempt := snapshotFromJob(row.Job)
	if row.Interrupted {
		attempt.Status = service.JobStatusFailed
	}
	return attempt, nil
}

func (s *ItemUploadStore) ListCompletedOutfitRatings(ctx context.Context, userID, outfitID uuid.UUID) ([]service.JobSnapshot, error) {
	jobs, err := s.queries.ListCompletedOutfitRatings(ctx, db.ListCompletedOutfitRatingsParams{UserID: userID, OutfitID: outfitID})
	if err != nil {
		return nil, err
	}
	out := make([]service.JobSnapshot, len(jobs))
	for i, job := range jobs {
		out[i] = snapshotFromJob(job)
	}
	return out, nil
}

func (s *ItemUploadStore) ListCompletedRatingsForOutfits(ctx context.Context, userID uuid.UUID, outfitIDs []uuid.UUID) ([]service.JobSnapshot, error) {
	jobs, err := s.queries.ListCompletedRatingsForOutfits(ctx, db.ListCompletedRatingsForOutfitsParams{UserID: userID, OutfitIds: outfitIDs})
	if err != nil {
		return nil, fmt.Errorf("failed to list completed ratings for outfits: %w", err)
	}
	out := make([]service.JobSnapshot, len(jobs))
	for i, job := range jobs {
		out[i] = snapshotFromJob(job)
	}
	return out, nil
}

func (s *ItemUploadStore) ListRecentOutfitRatingActivity(ctx context.Context, userID uuid.UUID, limit int32) ([]service.OutfitRatingActivity, error) {
	rows, err := s.queries.ListRecentOutfitRatingActivity(ctx, db.ListRecentOutfitRatingActivityParams{UserID: userID, RowLimit: limit})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit rating activity: %w", err)
	}
	out := make([]service.OutfitRatingActivity, len(rows))
	for i, row := range rows {
		out[i] = service.OutfitRatingActivity{OutfitID: row.OutfitID, Name: row.Name, IsDraft: row.IsDraft, Status: string(row.Status), UpdatedAt: timeFromTimestamptz(row.UpdatedAt)}
	}
	return out, nil
}

func (s *ItemUploadStore) ListBuyCheckJobs(ctx context.Context, wantIDs []uuid.UUID) ([]service.BuyCheckJob, error) {
	rows, err := s.queries.ListJobsForWants(ctx, db.ListJobsForWantsParams{Kind: service.BuyCheckJobKind, WantIds: wantIDs})
	if err != nil {
		return nil, fmt.Errorf("failed to list buy check jobs: %w", err)
	}
	out := make([]service.BuyCheckJob, len(rows))
	for i, r := range rows {
		out[i] = service.BuyCheckJob{WantID: r.WantID, Job: snapshotFromJob(db.Job{
			ID: r.ID, UserID: r.UserID, Kind: r.Kind, Label: r.Label, Status: r.Status, RiverJobID: r.RiverJobID,
			Payload: r.Payload, Result: r.Result, ErrorMessage: r.ErrorMessage, ResourceType: r.ResourceType,
			ResourceID: r.ResourceID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})}
	}
	return out, nil
}
