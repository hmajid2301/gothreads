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
		UserID:       params.UserID,
		TokenHash:    params.TokenHash,
		Label:        firstNonEmptyPtr(params.Label),
		ExpiresAt:    expiresAt,
		OutfitID:     nullUUID(params.OutfitID),
		PasswordHash: params.PasswordHash,
		ShowSizes:    params.ShowSizes,
	})
	if err != nil {
		return service.ShareLink{}, fmt.Errorf("failed to create share link: %w", mapNotFound(err))
	}
	outfitName := ""
	if row.OutfitID.Valid {
		outfitName, err = s.queries.GetOutfitName(ctx, row.OutfitID.UUID)
		if err != nil {
			return service.ShareLink{}, fmt.Errorf("failed to get shared outfit name: %w", err)
		}
	}
	return toShareLink(row, outfitName), nil
}

func (s *ShareStore) ListShareLinks(ctx context.Context) ([]service.ShareLink, error) {
	rows, err := s.queries.ListShareLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list share links: %w", err)
	}
	links := make([]service.ShareLink, len(rows))
	for i, r := range rows {
		links[i] = toShareLink(r.ShareLink, ptrToString(r.OutfitName))
	}
	return links, nil
}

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
	return service.ShareOwner{ID: row.ID, Name: row.Name, OutfitID: uuidPtr(row.OutfitID), PasswordHash: row.PasswordHash, ShowSizes: row.ShowSizes}, nil
}

func toShareLink(row db.ShareLink, outfitName string) service.ShareLink {
	link := service.ShareLink{
		ID:          row.ID,
		Label:       ptrToString(row.Label),
		CreatedAt:   timeFromTimestamptz(row.CreatedAt),
		OutfitID:    uuidPtr(row.OutfitID),
		OutfitName:  outfitName,
		HasPassword: len(row.PasswordHash) > 0,
		ShowSizes:   row.ShowSizes,
	}
	if row.ExpiresAt.Valid {
		link.ExpiresAt = toPtr(row.ExpiresAt.Time)
	}
	return link
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func uuidPtr(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}
