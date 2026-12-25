package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *TripStore) TripWashPrompt(ctx context.Context, query service.TripWashPromptQuery) (*service.TripWashPrompt, error) {
	if !tripOwner(ctx, query.Owner) {
		return nil, service.ErrNotFound
	}
	rows, err := s.queries.TripsNeedingWashPrompt(ctx, db.TripsNeedingWashPromptParams{
		UserID: query.Owner,
		Today:  pgtype.Date{Time: query.Today, Valid: true},
		Since:  pgtype.Date{Time: query.Since, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to find trips needing a wash prompt: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &service.TripWashPrompt{TripID: rows[0].ID, Destination: rows[0].Destination, ItemIDs: rows[0].ItemIds}, nil
}

func (s *TripStore) DismissTripWashPrompt(ctx context.Context, owner, tripID uuid.UUID) error {
	if !tripOwner(ctx, owner) {
		return service.ErrNotFound
	}
	count, err := s.queries.DismissTripWashPrompt(ctx, db.DismissTripWashPromptParams{ID: tripID, UserID: owner})
	if err != nil {
		return fmt.Errorf("failed to dismiss trip wash prompt: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *TripStore) TripSpans(ctx context.Context, query service.TripSpansQuery) ([]service.TripSpan, error) {
	if !tripOwner(ctx, query.Owner) {
		return nil, service.ErrNotFound
	}
	rows, err := s.queries.ListTripSpans(ctx, db.ListTripSpansParams{
		UserID:  query.Owner,
		FromDay: pgtype.Date{Time: query.From, Valid: true},
		ToDay:   pgtype.Date{Time: query.To, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list trips in range: %w", err)
	}
	spans := make([]service.TripSpan, len(rows))
	for i, row := range rows {
		spans[i] = service.TripSpan{ID: row.ID, Destination: row.Destination, Depart: row.DepartOn.Time.UTC(), Return: row.ReturnOn.Time.UTC()}
	}
	return spans, nil
}

func (s *TripStore) TripPieceFlags(ctx context.Context, query service.TripPieceFlagsQuery) ([]service.TripPieceFlag, error) {
	if !tripOwner(ctx, query.Owner) {
		return nil, service.ErrNotFound
	}
	rows, err := s.queries.ListTripPieceFlags(ctx, db.ListTripPieceFlagsParams{UserID: query.Owner, TripIds: query.TripIDs})
	if err != nil {
		return nil, fmt.Errorf("failed to list trip pieces: %w", err)
	}
	flags := make([]service.TripPieceFlag, len(rows))
	for i, row := range rows {
		flags[i] = service.TripPieceFlag{TripID: row.TripID, ItemID: row.ItemID, Packed: row.Packed, Worn: row.Worn}
	}
	return flags, nil
}
