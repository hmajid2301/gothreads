package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type OccasionStore struct {
	queries *db.Queries
}

func NewOccasionStore(pool *pgxpool.Pool) *OccasionStore {
	return &OccasionStore{queries: db.New(pool)}
}

func (s *OccasionStore) ListOccasions(ctx context.Context) ([]service.Occasion, error) {
	rows, err := s.queries.ListOccasions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list occasions: %w", err)
	}
	out := make([]service.Occasion, len(rows))
	for i, r := range rows {
		out[i] = toOccasion(r.ID, r.Name, r.ArchivedAt)
	}
	return out, nil
}

func (s *OccasionStore) EnsureOccasion(ctx context.Context, name string) (service.Occasion, error) {
	r, err := s.queries.EnsureOccasion(ctx, name)
	if err != nil {
		return service.Occasion{}, fmt.Errorf("failed to ensure occasion: %w", err)
	}
	return toOccasion(r.ID, r.Name, r.ArchivedAt), nil
}

func (s *OccasionStore) RenameOccasion(ctx context.Context, id uuid.UUID, name string) (service.Occasion, error) {
	r, err := s.queries.RenameOccasion(ctx, db.RenameOccasionParams{ID: id, Name: name})
	if err != nil {
		if isUniqueViolation(err) {
			return service.Occasion{}, service.ErrOccasionExists
		}
		return service.Occasion{}, fmt.Errorf("failed to rename occasion: %w", mapNotFound(err))
	}
	return toOccasion(r.ID, r.Name, r.ArchivedAt), nil
}

func (s *OccasionStore) ArchiveOccasion(ctx context.Context, id uuid.UUID) (service.Occasion, error) {
	r, err := s.queries.ArchiveOccasion(ctx, id)
	if err != nil {
		return service.Occasion{}, fmt.Errorf("failed to archive occasion: %w", mapNotFound(err))
	}
	return toOccasion(r.ID, r.Name, r.ArchivedAt), nil
}

func (s *OccasionStore) ListOccasionWearCounts(ctx context.Context, from time.Time) ([]service.OccasionCount, error) {
	rows, err := s.queries.ListOccasionWearCounts(ctx, pgtype.Date{Time: from, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list occasion wear counts: %w", err)
	}
	out := make([]service.OccasionCount, len(rows))
	for i, r := range rows {
		out[i] = service.OccasionCount{Occasion: toOccasion(r.ID, r.Name, r.ArchivedAt), Count: int(r.WornCount)}
	}
	return out, nil
}

func toOccasion(id uuid.UUID, name string, archivedAt pgtype.Timestamptz) service.Occasion {
	return service.Occasion{ID: id, Name: name, Archived: archivedAt.Valid}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
