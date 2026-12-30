package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

const (
	uploadObjectOriginal  = "original"
	uploadObjectCandidate = "candidate"
	imageProxyPrefix      = "/images/"
)

type UploadObjectStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewUploadObjectStore(pool *pgxpool.Pool) *UploadObjectStore {
	return &UploadObjectStore{pool: pool, queries: db.New(pool)}
}

func RecordUploadOriginal(ctx context.Context, q *db.Queries, key string, jobID uuid.UUID) error {
	if err := q.RecordUploadObject(ctx, db.RecordUploadObjectParams{
		Key: key, JobID: uuid.NullUUID{UUID: jobID, Valid: true}, Role: uploadObjectOriginal,
	}); err != nil {
		return fmt.Errorf("failed to record upload original: %w", err)
	}
	return nil
}

type AdoptUploadOriginalInput struct {
	Key                string
	OldJobID, NewJobID uuid.UUID
}

func AdoptUploadOriginalForRetry(ctx context.Context, q *db.Queries, input AdoptUploadOriginalInput) error {
	n, err := q.AdoptUploadOriginalForRetry(ctx, db.AdoptUploadOriginalForRetryParams{
		Key:      input.Key,
		NewJobID: uuid.NullUUID{UUID: input.NewJobID, Valid: true},
		OldJobID: uuid.NullUUID{UUID: input.OldJobID, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("failed to adopt upload original for retry: %w", err)
	}
	if n == 0 {
		return service.ErrUploadPhotoGone
	}
	return nil
}

func (s *UploadObjectStore) ClaimExpiredUploadOriginal(ctx context.Context, key string) (bool, error) {
	n, err := s.queries.ClaimExpiredUploadOriginal(ctx, key)
	if err != nil {
		return false, fmt.Errorf("failed to claim expired upload original: %w", err)
	}
	return n > 0, nil
}

func (s *UploadObjectStore) RecordUploadCandidate(ctx context.Context, jobID uuid.UUID, key string) error {
	if err := s.queries.RecordUploadObject(ctx, db.RecordUploadObjectParams{
		Key: key, JobID: uuid.NullUUID{UUID: jobID, Valid: true}, Role: uploadObjectCandidate,
	}); err != nil {
		return fmt.Errorf("failed to record upload candidate: %w", err)
	}
	return nil
}

func (s *UploadObjectStore) ReleaseUploadCandidate(ctx context.Context, key string) error {
	if _, err := s.queries.ReleaseUploadCandidate(ctx, key); err != nil {
		return fmt.Errorf("failed to release upload candidate: %w", err)
	}
	return nil
}

func (s *UploadObjectStore) ListUploadObjectWork(ctx context.Context, batch int32) ([]service.UploadObjectWork, error) {
	rows, err := s.pool.Query(ctx, `SELECT key, user_id, work FROM public.list_upload_object_work($1)`, batch)
	if err != nil {
		return nil, fmt.Errorf("failed to query upload object work: %w", err)
	}
	work, err := pgx.CollectRows(rows, pgx.RowToStructByPos[service.UploadObjectWork])
	if err != nil {
		return nil, fmt.Errorf("failed to read upload object work: %w", err)
	}
	return work, nil
}

func (s *UploadObjectStore) SettleOrphanUploadCandidate(ctx context.Context, key string) (service.UploadObjectState, error) {
	state, err := s.queries.SettleOrphanUploadCandidate(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to settle orphan upload candidate: %w", err)
	}
	return service.UploadObjectState(state), nil
}

func (s *UploadObjectStore) SpareReferencedUploadObject(ctx context.Context, key string) (bool, error) {
	n, err := s.queries.SpareReferencedUploadObject(ctx, key)
	if err != nil {
		return false, fmt.Errorf("failed to spare referenced upload object: %w", err)
	}
	return n > 0, nil
}

func (s *UploadObjectStore) ListReferencedImageKeys(ctx context.Context) ([]string, error) {
	keys, err := s.queries.ListReferencedImageKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list referenced image keys: %w", err)
	}
	return keys, nil
}

func (s *UploadObjectStore) MarkUploadObjectDeleted(ctx context.Context, key string) error {
	if _, err := s.queries.MarkUploadObjectDeleted(ctx, key); err != nil {
		return fmt.Errorf("failed to mark upload object deleted: %w", err)
	}
	return nil
}

func (s *UploadObjectStore) RecordUploadObjectDeleteFailure(ctx context.Context, key string, deleteErr error) error {
	msg := deleteErr.Error()
	if err := s.queries.RecordUploadObjectDeleteFailure(ctx, db.RecordUploadObjectDeleteFailureParams{
		Key: key, LastError: &msg,
	}); err != nil {
		return fmt.Errorf("failed to record upload object delete failure: %w", err)
	}
	return nil
}
