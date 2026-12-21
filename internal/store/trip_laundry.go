package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *TripStore) CountPlannedWears(ctx context.Context, input service.PlannedWearsInput) (map[uuid.UUID]int, error) {
	if !tripOwner(ctx, input.Owner) {
		return nil, service.ErrNotFound
	}
	rows, err := s.queries.CountPlannedWears(ctx, db.CountPlannedWearsParams{
		UserID:  input.Owner,
		FromDay: pgtype.Date{Time: input.From, Valid: true},
		ToDay:   pgtype.Date{Time: input.To, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to count planned wears: %w", err)
	}
	wears := make(map[uuid.UUID]int, len(rows))
	for _, row := range rows {
		wears[row.ItemID] = int(row.Wears)
	}
	return wears, nil
}

func (s *TripStore) IgnoreTripLaundry(ctx context.Context, input service.TripIgnoreLaundryInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, _ db.Trip) error {
			count, err := q.SetTripItemLaundryIgnored(ctx, db.SetTripItemLaundryIgnoredParams{TripID: input.TripID, ItemID: input.ItemID, UserID: input.Owner})
			if err != nil {
				return err
			}
			if count == 0 {
				return service.ErrNotFound
			}
			return nil
		},
	})
}
