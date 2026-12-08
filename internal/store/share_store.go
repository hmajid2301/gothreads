package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ShareStore struct {
	queries *db.Queries
}

func NewShareStore(queries *db.Queries) *ShareStore {
	return &ShareStore{queries: queries}
}

func (s *ShareStore) CreateShareLink(ctx context.Context, params service.CreateShareLinkParams) (service.ShareLink, error) {
	expiresAt := pgtype.Timestamptz{}
	if params.ExpiresAt != nil {
		expiresAt = pgtype.Timestamptz{Time: *params.ExpiresAt, Valid: true}
	}
	row, err := s.queries.CreateShareLink(ctx, db.CreateShareLinkParams{
		UserID:    params.UserID,
		TokenHash: params.TokenHash,
		Label:     firstNonEmptyPtr(params.Label),
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return service.ShareLink{}, fmt.Errorf("failed to create share link: %w", err)
	}
	return toShareLink(row), nil
}

func (s *ShareStore) ListShareLinks(ctx context.Context) ([]service.ShareLink, error) {
	rows, err := s.queries.ListShareLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list share links: %w", err)
	}
	links := make([]service.ShareLink, len(rows))
	for i, r := range rows {
		links[i] = toShareLink(r)
	}
	return links, nil
}

// DeleteShareLink returns service.ErrNotFound when the link is missing or not
// visible to the current user.
func (s *ShareStore) DeleteShareLink(ctx context.Context, id uuid.UUID) error {
	n, err := s.queries.DeleteShareLink(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete share link: %w", err)
	}
	if n == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *ShareStore) GetShareOwner(ctx context.Context) (service.ShareOwner, error) {
	row, err := s.queries.GetShareOwner(ctx)
	if err != nil {
		return service.ShareOwner{}, fmt.Errorf("failed to get share owner: %w", mapNotFound(err))
	}
	return service.ShareOwner{ID: row.ID, Name: row.Name}, nil
}

func toShareLink(row db.ShareLink) service.ShareLink {
	link := service.ShareLink{
		ID:        row.ID,
		Label:     ptrToString(row.Label),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
	}
	if row.ExpiresAt.Valid {
		link.ExpiresAt = toPtr(row.ExpiresAt.Time)
	}
	return link
}
