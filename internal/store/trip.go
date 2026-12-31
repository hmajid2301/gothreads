package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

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
	params := db.CreateTripParams{
		UserID: owner, Destination: settings.Destination, Bag: string(settings.Bag),
		DepartOn: pgtype.Date{Time: settings.Depart, Valid: true}, ReturnOn: pgtype.Date{Time: settings.Return, Valid: true},
		ShoeCap: tripShoeCap(settings.ShoeCap), Prompt: settings.Prompt,
		Latitude: tripLatitude(settings.Location), Longitude: tripLongitude(settings.Location),
	}
	var row db.Trip
	create := func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := rejectTripOverlap(ctx, q, db.TripOverlapsParams{UserID: owner, DepartOn: params.DepartOn, ReturnOn: params.ReturnOn}); err != nil {
			return err
		}
		var err error
		row, err = q.CreateTrip(ctx, params)
		return err
	}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, create)
	if isSerializationFailure(err) {
		err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, create)
	}
	if err != nil {
		return service.Trip{}, fmt.Errorf("failed to create trip: %w", mapNotFound(err))
	}
	return toTrip(row), nil
}

func tripOverlap(ctx context.Context, q *db.Queries, params db.TripOverlapsParams) (string, error) {
	row, err := q.TripOverlaps(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to check trip dates: %w", err)
	}
	return row.Destination, nil
}

func rejectTripOverlap(ctx context.Context, q *db.Queries, params db.TripOverlapsParams) error {
	destination, err := tripOverlap(ctx, q, params)
	if err != nil {
		return err
	}
	if destination != "" {
		return service.TripOverlapError{Destination: destination}
	}
	return nil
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
		if err := loadTripPlans(ctx, q, owner, trips); err != nil {
			return err
		}
		return projectMissingTripPieces(ctx, q, trips)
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
		trips[0].OverlapWith, err = tripOverlap(ctx, q, db.TripOverlapsParams{UserID: owner, ExcludeID: id, DepartOn: row.DepartOn, ReturnOn: row.ReturnOn})
		if err != nil {
			return err
		}
		if err := loadTripPlans(ctx, q, owner, trips[:]); err != nil {
			return err
		}
		return projectMissingTripPieces(ctx, q, trips[:])
	})
	if err != nil {
		return service.Trip{}, fmt.Errorf("failed to get trip: %w", err)
	}
	return trips[0], nil
}

func rejectConfirmedTripDay(ctx context.Context, q *db.Queries, params db.TripDayIsConfirmedParams) error {
	if err := q.LockCalendarDay(ctx, params.WornOn); err != nil {
		return err
	}
	confirmed, err := q.TripDayIsConfirmed(ctx, params)
	if err != nil {
		return err
	}
	if confirmed {
		return service.ErrTripDayConfirmed
	}
	return nil
}

func isSerializationFailure(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40001"
}

func (s *TripStore) UpdateTripSettings(ctx context.Context, input service.UpdateTripSettingsInput) (service.Trip, error) {
	if !tripOwner(ctx, input.Owner) {
		return service.Trip{}, service.ErrNotFound
	}
	settings := input.Settings
	depart := pgtype.Date{Time: settings.Depart, Valid: true}
	ret := pgtype.Date{Time: settings.Return, Valid: true}
	var trips [1]service.Trip
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		current, err := q.LockTrip(ctx, db.LockTripParams{UserID: input.Owner, ID: input.TripID})
		if err != nil {
			return mapNotFound(err)
		}
		if current.PlanVersion != input.ExpectedVersion {
			return service.ErrTripConflict
		}
		if err := rejectTripOverlap(ctx, q, db.TripOverlapsParams{UserID: input.Owner, ExcludeID: input.TripID, DepartOn: depart, ReturnOn: ret}); err != nil {
			return err
		}
		if err := q.DropShadowedTripLooks(ctx, input.TripID); err != nil {
			return err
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
			days, err := q.ListTripDays(ctx, db.ListTripDaysParams{UserID: input.Owner, TripIds: []uuid.UUID{input.TripID}})
			if err != nil {
				return err
			}
			var ids []uuid.UUID
			for _, day := range days {
				if day.LookDate.Time.Before(depart.Time) || day.LookDate.Time.After(ret.Time) {
					ids = append(ids, day.ItemIds...)
				}
			}
			if _, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: ids}); err != nil {
				return err
			}
			if err := q.DropTripLooksOutsideDates(ctx, db.DropTripLooksOutsideDatesParams{TripID: input.TripID, DepartOn: depart, ReturnOn: ret}); err != nil {
				return err
			}
		}
		row, err := q.UpdateTripSettings(ctx, db.UpdateTripSettingsParams{
			ID: input.TripID, UserID: input.Owner, Destination: settings.Destination, Bag: string(settings.Bag),
			DepartOn: depart, ReturnOn: ret, ShoeCap: tripShoeCap(settings.ShoeCap), Prompt: settings.Prompt,
			Latitude: tripLatitude(settings.Location), Longitude: tripLongitude(settings.Location),
		})
		if err != nil {
			return mapNotFound(err)
		}
		if err := syncTripItems(ctx, tripSync{q: q, trip: row}); err != nil {
			return err
		}
		trips[0] = toTrip(row)
		return loadTripPlans(ctx, q, input.Owner, trips[:])
	})
	if err != nil {
		if isSerializationFailure(err) {
			return service.Trip{}, service.ErrTripConflict
		}
		return service.Trip{}, fmt.Errorf("failed to update trip settings: %w", err)
	}
	return trips[0], nil
}

func (s *TripStore) SetTripLook(ctx context.Context, input service.SetTripLookInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, current db.Trip) error {
			if !tripIncludesDay(current, input.Day) {
				return service.ErrInvalidTripDay
			}
			date := tripDBDate(input.Day)
			if err := rejectConfirmedTripDay(ctx, q, db.TripDayIsConfirmedParams{UserID: input.Owner, WornOn: date}); err != nil {
				return err
			}
			ids := input.ItemIDs
			days, err := q.ListTripDays(ctx, db.ListTripDaysParams{UserID: input.Owner, TripIds: []uuid.UUID{input.TripID}})
			if err != nil {
				return err
			}
			affected := ids
			for _, day := range days {
				if day.LookDate.Time.Equal(input.Day) {
					affected = slices.Concat(ids, day.ItemIds)
					break
				}
			}
			owned, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: affected})
			if err != nil {
				return err
			}
			if len(ids) != 0 {
				ids = slices.DeleteFunc(owned, func(id uuid.UUID) bool { return !slices.Contains(ids, id) })
				if err := q.AddTripItems(ctx, db.AddTripItemsParams{TripID: input.TripID, ItemIds: ids}); err != nil {
					return err
				}
			}
			return replaceTripLook(ctx, q, db.AddTripLookItemsParams{
				TripID: input.TripID, LookDate: date, ItemIds: ids,
			}, input.Title)
		},
	})
}

func (s *TripStore) GetTripDraftJob(ctx context.Context, owner, jobID uuid.UUID) (service.JobSnapshot, error) {
	if !tripOwner(ctx, owner) {
		return service.JobSnapshot{}, service.ErrNotFound
	}
	job, err := s.queries.GetTripDraftJob(ctx, db.GetTripDraftJobParams{ID: jobID, UserID: owner})
	if err != nil {
		return service.JobSnapshot{}, mapNotFound(err)
	}
	return snapshotFromJob(job), nil
}

func (s *TripStore) ListTripDraftWardrobe(ctx context.Context, owner uuid.UUID) ([]service.Item, error) {
	if !tripOwner(ctx, owner) {
		return nil, service.ErrNotFound
	}
	rows, err := s.queries.ListTripDraftWardrobe(ctx, owner)
	if err != nil {
		return nil, err
	}
	items := make([]service.Item, 0, len(rows))
	for _, row := range rows {
		item := service.Item{
			ID: row.ID, UserID: row.UserID, Name: row.Name, Category: row.Category, Color: ptrToString(row.Color), ImageURL: ptrToString(row.ImageUrl),
			InWash: row.InWash, AtRepair: row.AtRepair, RepairDueOn: datePtrFromPg(row.RepairDueOn),
		}
		if row.FitLevel != nil {
			item.Fit.Level = service.FitLevel(*row.FitLevel)
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *TripStore) ApplyTripDraft(ctx context.Context, input service.ApplyTripDraftInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, current db.Trip) error {
			plan := []service.Trip{toTrip(current)}
			if err := loadTripPlans(ctx, q, input.Owner, plan); err != nil {
				return err
			}
			if !input.Plan.Equal(plan[0].DraftPlan()) {
				return service.ErrTripConflict
			}
			occupied := make(map[time.Time]service.TripDay, len(plan[0].Days))
			for _, day := range plan[0].Days {
				occupied[day.Date] = day
			}
			mustBeActive := make(map[uuid.UUID]bool)
			for _, piece := range plan[0].Pieces {
				mustBeActive[piece.Item.ID] = false
			}
			var incoming []uuid.UUID
			var changes []service.TripDay
			seen := make(map[time.Time]bool, len(input.Days))
			for _, day := range input.Days {
				if !tripIncludesDay(current, day.Date) || day.Date != day.Date.Truncate(24*time.Hour).UTC() || seen[day.Date] || len(day.ItemIDs) == 0 {
					return service.ErrTripConflict
				}
				seen[day.Date] = true
				for _, id := range day.ItemIDs {
					mustBeActive[id] = true
				}
				if prior, exists := occupied[day.Date]; exists && (!prior.Proposed || !input.ReplaceOccupied) {
					continue
				}
				incoming = append(incoming, day.ItemIDs...)
				changes = append(changes, day)
			}
			ids := make([]uuid.UUID, 0, len(mustBeActive))
			for id := range mustBeActive {
				ids = append(ids, id)
			}
			// Lock wardrobe rows before trip child writes: deletes cascade and archiving updates non-key columns.
			locked, err := q.LockTripDraftWardrobeItems(ctx, db.LockTripDraftWardrobeItemsParams{UserID: input.Owner, ItemIds: ids})
			if err != nil {
				return err
			}
			if len(locked) != len(ids) {
				return service.ErrTripConflict
			}
			for _, item := range locked {
				if mustBeActive[item.ID] && !item.Active {
					return service.ErrTripConflict
				}
			}
			if len(changes) == 0 {
				return service.ErrNoTripDraftChanges
			}
			if err := q.AddTripItems(ctx, db.AddTripItemsParams{TripID: input.TripID, ItemIds: incoming}); err != nil {
				return err
			}
			for _, day := range changes {
				if err := replaceTripLook(ctx, q, db.AddTripLookItemsParams{
					TripID: input.TripID, LookDate: pgtype.Date{Time: day.Date, Valid: true}, ItemIds: day.ItemIDs,
				}, day.Title); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

func (s *TripStore) SetTripExtra(ctx context.Context, input service.SetTripExtraInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, _ db.Trip) error {
			if _, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: []uuid.UUID{input.ItemID}}); err != nil {
				return err
			}
			return q.SetTripItemExtra(ctx, db.SetTripItemExtraParams{TripID: input.TripID, ItemID: input.ItemID, Extra: input.Extra})
		},
	})
}

func (s *TripStore) AddTripExtras(ctx context.Context, input service.AddTripExtrasInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, _ db.Trip) error {
			ids, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: input.ItemIDs})
			if err != nil {
				return err
			}
			return q.AddTripExtras(ctx, db.AddTripExtrasParams{TripID: input.TripID, ItemIds: ids, Packed: input.Packed})
		},
	})
}

func (s *TripStore) CopyOutfitToDays(ctx context.Context, input service.CopyOutfitToDaysInput) (service.Trip, service.TripBatchResult, error) {
	var result service.TripBatchResult
	trip, err := s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, current db.Trip) error {
			if len(input.Days) == 0 {
				return service.ErrInvalidTripDay
			}
			for _, day := range input.Days {
				if !tripIncludesDay(current, day) {
					return service.ErrInvalidTripDay
				}
			}
			dates := slices.Clone(input.Days)
			slices.SortFunc(dates, time.Time.Compare)
			for _, day := range dates {
				if err := q.LockCalendarDay(ctx, tripDBDate(day)); err != nil {
					return err
				}
			}
			plans := []service.Trip{toTrip(current)}
			if err := loadTripPlans(ctx, q, input.Owner, plans); err != nil {
				return err
			}
			if err := checkTripOutfit(ctx, q, db.GetTripOutfitParams{OutfitID: input.OutfitID, UserID: input.Owner}); err != nil {
				return err
			}
			for _, day := range dates {
				occupied := slices.ContainsFunc(plans[0].Days, func(planned service.TripDay) bool { return planned.Date.Equal(day) })
				if occupied {
					result.Skipped++
					continue
				}
				if err := writeConfirmedTripDay(ctx, q, confirmedTripDay{tripID: current.ID, outfitID: input.OutfitID, day: day, today: input.Today}); err != nil {
					return err
				}
				result.Added++
			}
			return nil
		},
	})
	if err != nil {
		return service.Trip{}, service.TripBatchResult{}, err
	}
	return trip, result, nil
}

type tripSync struct {
	q    *db.Queries
	trip db.Trip
}

func syncTripItems(ctx context.Context, input tripSync) error {
	q, trip := input.q, input.trip
	if err := q.DropShadowedTripLooks(ctx, trip.ID); err != nil {
		return fmt.Errorf("failed to drop superseded trip looks: %w", err)
	}
	if err := q.PruneTripItems(ctx, trip.ID); err != nil {
		return fmt.Errorf("failed to prune trip pieces: %w", err)
	}
	days, err := q.ListCalendarDaysInRange(ctx, db.ListCalendarDaysInRangeParams{FromDay: trip.DepartOn, ToDay: trip.ReturnOn})
	if err != nil {
		return fmt.Errorf("failed to load calendar days in range: %w", err)
	}
	if len(days) == 0 {
		return nil
	}
	present, err := q.ListTripItemIDs(ctx, trip.ID)
	if err != nil {
		return fmt.Errorf("failed to load trip pieces: %w", err)
	}
	have := make(map[uuid.UUID]struct{}, len(present))
	for _, id := range present {
		have[id] = struct{}{}
	}
	var missing []uuid.UUID
	for _, day := range days {
		for _, id := range day.ItemIds {
			if _, ok := have[id]; ok {
				continue
			}
			have[id] = struct{}{}
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	ids, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: trip.UserID, ItemIds: missing})
	if err != nil {
		return err
	}
	if err := q.AddTripItems(ctx, db.AddTripItemsParams{TripID: trip.ID, ItemIds: ids}); err != nil {
		return fmt.Errorf("failed to add trip pieces from the calendar: %w", err)
	}
	return nil
}

func (s *TripStore) SetTripPacking(ctx context.Context, input service.SetTripPackingInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID,
		apply: func(q *db.Queries, _ db.Trip) error {
			count, err := q.SetTripItemPacking(ctx, db.SetTripItemPackingParams{
				TripID: input.TripID, ItemID: input.ItemID, UserID: input.Owner, Worn: input.Worn, Packed: input.Packed,
			})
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

func (s *TripStore) SetTripPacked(ctx context.Context, input service.SetTripPackedInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID,
		apply: func(q *db.Queries, _ db.Trip) error {
			count, err := q.SetTripItemPacked(ctx, db.SetTripItemPackedParams{
				TripID: input.TripID, ItemID: input.ItemID, UserID: input.Owner, Packed: input.Packed,
			})
			if err != nil {
				return err
			}
			if count == 0 {
				return service.ErrTripConflict
			}
			return nil
		},
	})
}

type tripMutation struct {
	owner, id  uuid.UUID
	version    *int64
	shouldBump func() bool
	apply      func(*db.Queries, db.Trip) error
}

func (s *TripStore) mutateTrip(ctx context.Context, mutation tripMutation) (service.Trip, error) {
	if !tripOwner(ctx, mutation.owner) {
		return service.Trip{}, service.ErrNotFound
	}
	var trips [1]service.Trip
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		current, err := q.LockTrip(ctx, db.LockTripParams{UserID: mutation.owner, ID: mutation.id})
		if err != nil {
			return mapNotFound(err)
		}
		if mutation.version != nil && current.PlanVersion != *mutation.version {
			return service.ErrTripConflict
		}
		// Reads only project calendar pieces, so persist them before apply targets their trip_items rows.
		if err := syncTripItems(ctx, tripSync{q: q, trip: current}); err != nil {
			return err
		}
		if err := mutation.apply(q, current); err != nil {
			return err
		}
		if err := syncTripItems(ctx, tripSync{q: q, trip: current}); err != nil {
			return err
		}
		if mutation.version != nil && (mutation.shouldBump == nil || mutation.shouldBump()) {
			current, err = q.BumpTripPlanVersion(ctx, db.BumpTripPlanVersionParams{ID: mutation.id, UserID: mutation.owner})
			if err != nil {
				return mapNotFound(err)
			}
		}
		trips[0] = toTrip(current)
		return loadTripPlans(ctx, q, mutation.owner, trips[:])
	})
	if err != nil {
		if isSerializationFailure(err) {
			return service.Trip{}, service.ErrTripConflict
		}
		return service.Trip{}, fmt.Errorf("failed to edit trip: %w", err)
	}
	return trips[0], nil
}

func tripIncludesDay(trip db.Trip, day time.Time) bool {
	return !day.IsZero() && !day.Before(trip.DepartOn.Time) && !day.After(trip.ReturnOn.Time)
}

func lockTripWardrobe(ctx context.Context, q *db.Queries, params db.LockTripWardrobeItemsParams) ([]uuid.UUID, error) {
	if len(params.ItemIds) == 0 {
		return nil, nil
	}
	// Wardrobe deletes cascade from items to canonical trip pieces to look links.
	ids, err := q.LockTripWardrobeItems(ctx, params)
	if err != nil {
		return nil, err
	}
	unique := make(map[uuid.UUID]struct{}, len(params.ItemIds))
	for _, id := range params.ItemIds {
		unique[id] = struct{}{}
	}
	if len(ids) != len(unique) {
		return nil, service.ErrNotFound
	}
	return ids, nil
}

func replaceTripLook(ctx context.Context, q *db.Queries, look db.AddTripLookItemsParams, title string) error {
	if err := q.DeleteTripLook(ctx, db.DeleteTripLookParams{TripID: look.TripID, LookDate: look.LookDate}); err != nil {
		return err
	}
	if len(look.ItemIds) == 0 {
		return nil
	}
	if err := q.AddTripLook(ctx, db.AddTripLookParams{TripID: look.TripID, LookDate: look.LookDate, Title: title}); err != nil {
		return err
	}
	return q.AddTripLookItems(ctx, look)
}

func (s *TripStore) DeleteTrip(ctx context.Context, owner, id uuid.UUID) error {
	if !tripOwner(ctx, owner) {
		return service.ErrNotFound
	}
	var count int64
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.DeleteTripDraftOutfits(ctx, id); err != nil {
			return err
		}
		var err error
		count, err = q.DeleteTrip(ctx, db.DeleteTripParams{UserID: owner, ID: id})
		return err
	})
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
	proposed := make(map[uuid.UUID][]service.TripDay, len(trips))
	for _, row := range days {
		proposed[row.TripID] = append(proposed[row.TripID], service.TripDay{
			Date: row.LookDate.Time.UTC(), Title: row.Title, ItemIDs: row.ItemIds, Proposed: true,
		})
	}
	calendar, err := q.ListTripCalendarDays(ctx, db.ListTripCalendarDaysParams{UserID: owner, TripIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load trip calendar days: %w", err)
	}
	confirmed := make(map[uuid.UUID][]db.ListCalendarDaysInRangeRow, len(trips))
	for _, row := range calendar {
		confirmed[row.TripID] = append(confirmed[row.TripID], db.ListCalendarDaysInRangeRow{
			WornOn: row.WornOn, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: row.Status, ItemIds: row.ItemIds,
		})
	}
	for i := range trips {
		trips[i].Days = mergeTripDays(confirmed[trips[i].ID], proposed[trips[i].ID])
	}
	pieces, err := q.ListTripPieces(ctx, db.ListTripPiecesParams{UserID: owner, TripIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load trip pieces: %w", err)
	}
	for _, row := range pieces {
		trip := &trips[positions[row.TripItem.TripID]]
		item := service.ItemFromRow(row.Item)
		item.Laundry.Threshold = item.EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
		trip.Pieces = append(trip.Pieces, service.TripPiece{
			Item:  item,
			Extra: row.TripItem.Extra, Worn: row.TripItem.Worn, Packed: row.TripItem.Packed, LaundryIgnored: row.TripItem.LaundryIgnored,
		})
	}
	return nil
}

func projectMissingTripPieces(ctx context.Context, q *db.Queries, trips []service.Trip) error {
	missing := make(map[uuid.UUID][]int)
	for i, trip := range trips {
		seen := make(map[uuid.UUID]bool, len(trip.Pieces))
		for _, piece := range trip.Pieces {
			seen[piece.Item.ID] = true
		}
		for _, day := range trip.Days {
			if day.Proposed {
				continue
			}
			for _, id := range day.ItemIDs {
				if !seen[id] {
					missing[id] = append(missing[id], i)
					seen[id] = true
				}
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	ids := slices.Collect(maps.Keys(missing))
	items, err := q.ListMissingTripPieceItems(ctx, ids)
	if err != nil {
		return fmt.Errorf("failed to load unpacked calendar pieces: %w", err)
	}
	for _, row := range items {
		item := service.ItemFromRow(row.Item)
		item.Laundry.Threshold = item.EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
		for _, i := range missing[item.ID] {
			trips[i].Pieces = append(trips[i].Pieces, service.TripPiece{Item: item})
		}
	}
	return nil
}

func mergeTripDays(confirmed []db.ListCalendarDaysInRangeRow, proposed []service.TripDay) []service.TripDay {
	if len(confirmed) == 0 {
		return proposed
	}
	merged := make([]service.TripDay, 0, len(confirmed)+len(proposed))
	taken := make(map[time.Time]int, len(confirmed))
	for _, row := range confirmed {
		date := row.WornOn.Time.UTC()
		if i, present := taken[date]; present {
			for _, id := range row.ItemIds {
				if !slices.Contains(merged[i].ItemIDs, id) {
					merged[i].ItemIDs = append(merged[i].ItemIDs, id)
				}
			}
			continue
		}
		taken[date] = len(merged)
		merged = append(merged, service.TripDay{
			Date: date, Title: row.OutfitName, ItemIDs: slices.Clone(row.ItemIds), OutfitItemIDs: slices.Clone(row.ItemIds),
			OutfitID: row.OutfitID, Status: service.OutfitDayStatus(row.Status),
		})
	}
	for _, day := range proposed {
		if _, clash := taken[day.Date]; !clash {
			merged = append(merged, day)
		}
	}
	slices.SortFunc(merged, func(a, b service.TripDay) int { return a.Date.Compare(b.Date) })
	return merged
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
	if row.Latitude != nil && row.Longitude != nil {
		settings.Location = &service.Location{Name: row.Destination, Latitude: *row.Latitude, Longitude: *row.Longitude}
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

func tripLatitude(loc *service.Location) *float64 {
	if loc == nil {
		return nil
	}
	return &loc.Latitude
}

func tripLongitude(loc *service.Location) *float64 {
	if loc == nil {
		return nil
	}
	return &loc.Longitude
}
