package store

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type WearStore struct {
	queries *db.Queries
}

func NewWearStore(queries *db.Queries) *WearStore {
	return &WearStore{queries: queries}
}

// CreateWearEvent appends a wear event and increments the item's cached wear
// count atomically. Returns service.ErrNotFound when the item is missing or not
// visible to the current user.
func (s *WearStore) CreateWearEvent(ctx context.Context, input service.CreateWearEventInput) (service.WearEvent, error) {
	row, err := s.queries.CreateWearEvent(ctx, db.CreateWearEventParams{
		ItemID: input.ItemID,
		WornOn: pgtype.Date{Time: input.WornOn, Valid: true},
		Source: string(input.Source),
		Notes:  firstNonEmptyPtr(input.Notes),
	})
	if err != nil {
		return service.WearEvent{}, fmt.Errorf("failed to create wear event: %w", mapNotFound(err))
	}

	return toWearEvent(db.WearHistory(row)), nil
}

func (s *WearStore) ListWearEventsForItem(ctx context.Context, itemID uuid.UUID) ([]service.WearEvent, error) {
	rows, err := s.queries.ListWearEventsForItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list wear events: %w", err)
	}

	out := make([]service.WearEvent, len(rows))
	for i, r := range rows {
		out[i] = toWearEvent(r)
	}
	return out, nil
}

func toWearEvent(w db.WearHistory) service.WearEvent {
	return service.WearEvent{
		ID:        w.ID,
		UserID:    w.UserID,
		ItemID:    w.ItemID,
		WornOn:    dateToTime(w.WornOn),
		Source:    service.WearSource(w.Source),
		Notes:     ptrToString(w.Notes),
		CreatedAt: timeFromTimestamptz(w.CreatedAt),
	}
}

func dateToTime(d pgtype.Date) time.Time {
	if !d.Valid {
		return time.Time{}
	}
	return d.Time
}
