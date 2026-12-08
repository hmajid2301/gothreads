package store

import (
	"context"
	"fmt"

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

	return service.WearEvent{
		ID:        row.ID,
		UserID:    row.UserID,
		ItemID:    row.ItemID,
		WornOn:    row.WornOn.Time, // worn_on is NOT NULL
		Source:    service.WearSource(row.Source),
		Notes:     ptrToString(row.Notes),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
		WearCount: int(row.WearCount),
		Laundry: service.Laundry{
			WearsSinceWash: int(row.WearsSinceWash),
			Threshold:      int(row.LaundryThreshold),
		},
		Price: toMoney(row.PriceMinor, row.Currency),
	}, nil
}

// MarkItemWashed resets the item's wears-since-wash counter. Returns
// service.ErrNotFound when the item is missing or not visible to the current user.
func (s *WearStore) MarkItemWashed(ctx context.Context, itemID uuid.UUID) (service.Laundry, error) {
	row, err := s.queries.MarkItemWashed(ctx, itemID)
	if err != nil {
		return service.Laundry{}, fmt.Errorf("failed to mark item washed: %w", mapNotFound(err))
	}

	return service.Laundry{
		WearsSinceWash: int(row.WearsSinceWash),
		Threshold:      int(row.LaundryThreshold),
	}, nil
}
