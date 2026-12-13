package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type TripStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewTripStore(pool *pgxpool.Pool) *TripStore {
	return &TripStore{pool: pool, queries: db.New(pool)}
}

func tripOwner(ctx context.Context, owner uuid.UUID) bool {
	userID, shareToken := db.RLSContext(ctx)
	return shareToken == "" && owner != uuid.Nil && userID == owner.String()
}

func (s *TripStore) CreateTrip(ctx context.Context, owner uuid.UUID, settings service.TripSettings) (service.Trip, error) {
	if !tripOwner(ctx, owner) {
		return service.Trip{}, service.ErrNotFound
	}
	row, err := s.queries.CreateTrip(ctx, db.CreateTripParams{
		UserID: owner, Destination: settings.Destination, Bag: string(settings.Bag),
		DepartOn: pgtype.Date{Time: settings.Depart, Valid: true}, ReturnOn: pgtype.Date{Time: settings.Return, Valid: true},
		ShoeCap: tripShoeCap(settings.ShoeCap), Prompt: settings.Prompt,
	})
	if err != nil {
		return service.Trip{}, fmt.Errorf("failed to create trip: %w", mapNotFound(err))
	}
	return toTrip(row), nil
}

func (s *TripStore) ListTrips(ctx context.Context, owner uuid.UUID) ([]service.Trip, error) {
	if !tripOwner(ctx, owner) {
		return nil, service.ErrNotFound
	}
	var trips []service.Trip
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		rows, err := q.ListTrips(ctx, owner)
		if err != nil {
			return err
		}
		trips = make([]service.Trip, len(rows))
		for i, row := range rows {
			trips[i] = toTrip(row)
		}
		return loadTripPlans(ctx, q, owner, trips)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list trips: %w", err)
	}
	return trips, nil
}

func (s *TripStore) GetTrip(ctx context.Context, owner, id uuid.UUID) (service.Trip, error) {
	if !tripOwner(ctx, owner) {
		return service.Trip{}, service.ErrNotFound
	}
	var trips [1]service.Trip
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		row, err := q.GetTrip(ctx, db.GetTripParams{UserID: owner, ID: id})
		if err != nil {
			return mapNotFound(err)
		}
		trips[0] = toTrip(row)
		return loadTripPlans(ctx, q, owner, trips[:])
	})
	if err != nil {
		return service.Trip{}, fmt.Errorf("failed to get trip: %w", err)
	}
	return trips[0], nil
}

func (s *TripStore) UpdateTripSettings(ctx context.Context, input service.UpdateTripSettingsInput) (service.Trip, error) {
	if !tripOwner(ctx, input.Owner) {
		return service.Trip{}, service.ErrNotFound
	}
	settings := input.Settings
	depart := pgtype.Date{Time: settings.Depart, Valid: true}
	ret := pgtype.Date{Time: settings.Return, Valid: true}
	var trips [1]service.Trip
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		current, err := q.LockTrip(ctx, db.LockTripParams{UserID: input.Owner, ID: input.TripID})
		if err != nil {
			return mapNotFound(err)
		}
		if current.PlanVersion != input.ExpectedVersion {
			return service.ErrTripConflict
		}
		if !depart.Time.Equal(current.DepartOn.Time) || !ret.Time.Equal(current.ReturnOn.Time) {
			if !input.AllowDrop {
				wouldDrop, err := q.TripWouldDropLooks(ctx, db.TripWouldDropLooksParams{
					UserID: input.Owner, TripID: input.TripID, DepartOn: depart, ReturnOn: ret,
				})
				if err != nil {
					return err
				}
				if wouldDrop {
					return service.ErrTripWouldDropLooks
				}
			}
			if err := q.DropTripLooksOutsideDates(ctx, db.DropTripLooksOutsideDatesParams{TripID: input.TripID, DepartOn: depart, ReturnOn: ret}); err != nil {
				return err
			}
			if err := q.PruneTripItems(ctx, input.TripID); err != nil {
				return err
			}
		}
		row, err := q.UpdateTripSettings(ctx, db.UpdateTripSettingsParams{
			ID: input.TripID, UserID: input.Owner, Destination: settings.Destination, Bag: string(settings.Bag),
			DepartOn: depart, ReturnOn: ret, ShoeCap: tripShoeCap(settings.ShoeCap), Prompt: settings.Prompt,
		})
		if err != nil {
			return mapNotFound(err)
		}
		trips[0] = toTrip(row)
		return loadTripPlans(ctx, q, input.Owner, trips[:])
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "40001" {
			return service.Trip{}, service.ErrTripConflict
		}
		return service.Trip{}, fmt.Errorf("failed to update trip settings: %w", err)
	}
	return trips[0], nil
}

func (s *TripStore) DeleteTrip(ctx context.Context, owner, id uuid.UUID) error {
	if !tripOwner(ctx, owner) {
		return service.ErrNotFound
	}
	count, err := s.queries.DeleteTrip(ctx, db.DeleteTripParams{UserID: owner, ID: id})
	if err != nil {
		return fmt.Errorf("failed to delete trip: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func loadTripPlans(ctx context.Context, q *db.Queries, owner uuid.UUID, trips []service.Trip) error {
	if len(trips) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(trips))
	positions := make(map[uuid.UUID]int, len(trips))
	for i, trip := range trips {
		ids[i] = trip.ID
		positions[trip.ID] = i
	}
	days, err := q.ListTripDays(ctx, db.ListTripDaysParams{UserID: owner, TripIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load trip days: %w", err)
	}
	for _, row := range days {
		trip := &trips[positions[row.TripID]]
		trip.Days = append(trip.Days, service.TripDay{Date: row.LookDate.Time.UTC(), Title: row.Title, ItemIDs: row.ItemIds})
	}
	pieces, err := q.ListTripPieces(ctx, db.ListTripPiecesParams{UserID: owner, TripIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load trip pieces: %w", err)
	}
	for _, row := range pieces {
		trip := &trips[positions[row.TripItem.TripID]]
		trip.Pieces = append(trip.Pieces, service.TripPiece{
			Item:  toItemWithThreshold(row.Item, row.LaundryThreshold),
			Extra: row.TripItem.Extra, Worn: row.TripItem.Worn, Packed: row.TripItem.Packed,
		})
	}
	return nil
}

func toTrip(row db.Trip) service.Trip {
	settings := service.TripSettings{
		Destination: row.Destination, Depart: row.DepartOn.Time.UTC(), Return: row.ReturnOn.Time.UTC(),
		Bag: service.TripBag(row.Bag), Prompt: row.Prompt,
	}
	if row.ShoeCap != nil {
		cap := int(*row.ShoeCap)
		settings.ShoeCap = &cap
	}
	return service.Trip{ID: row.ID, Settings: settings, PlanVersion: row.PlanVersion}
}

func tripShoeCap(cap *int) *int64 {
	if cap == nil {
		return nil
	}
	value := int64(*cap)
	return &value
}
