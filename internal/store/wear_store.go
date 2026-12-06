package store

import (
	"context"
	"fmt"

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

	return service.WearEvent{
		ID:        row.ID,
		UserID:    row.UserID,
		ItemID:    row.ItemID,
		WornOn:    row.WornOn.Time, // worn_on is NOT NULL
		Source:    service.WearSource(row.Source),
		Notes:     ptrToString(row.Notes),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
		WearCount: int(row.WearCount),
	}, nil
}
