package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

const weatherUserPage = 100

type WeatherHistoryStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewWeatherHistoryStore(pool *pgxpool.Pool) *WeatherHistoryStore {
	return &WeatherHistoryStore{pool: pool, queries: db.New(pool)}
}

func (s *WeatherHistoryStore) ActiveUsersAfter(ctx context.Context, after uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.queries.ListActiveUserIDsAfter(ctx, db.ListActiveUserIDsAfterParams{After: after, PageSize: weatherUserPage})
	if err != nil {
		return nil, fmt.Errorf("failed to list active users: %w", err)
	}
	return ids, nil
}

func (s *WeatherHistoryStore) ImportRunning(ctx context.Context) (bool, error) {
	running, err := s.queries.ImportRunning(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to check running import: %w", err)
	}
	return running, nil
}

func (s *WeatherHistoryStore) WeatherHome(ctx context.Context) (service.WeatherHome, error) {
	row, err := s.queries.GetWeatherHistoryHome(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.WeatherHome{}, nil
	}
	if err != nil {
		return service.WeatherHome{}, fmt.Errorf("failed to read weather home: %w", err)
	}
	return weatherHome(db.GetWeatherHistoryHomeRow(row)), nil
}

func weatherHome(row db.GetWeatherHistoryHomeRow) service.WeatherHome {
	return service.WeatherHome{
		Generation: row.WeatherGeneration, Name: ptrToString(row.LocationName), Timezone: ptrToString(row.LocationTimezone),
		Latitude: row.Latitude, Longitude: row.Longitude,
	}
}

func (s *WeatherHistoryStore) FillWeatherTimezone(ctx context.Context, in service.WeatherZoneFill) (bool, error) {
	if !in.Home.Valid() {
		return false, nil
	}
	n, err := s.queries.FillWeatherHistoryTimezone(ctx, db.FillWeatherHistoryTimezoneParams{
		Timezone: &in.Zone, Generation: in.Home.Generation, Latitude: in.Home.Latitude, Longitude: in.Home.Longitude,
	})
	if err != nil {
		return false, fmt.Errorf("failed to fill weather home timezone: %w", err)
	}
	return n == 1, nil
}

func (s *WeatherHistoryStore) WeatherTrips(ctx context.Context, window service.WeatherWindow) ([]service.WeatherTripSpan, error) {
	rows, err := s.queries.ListWeatherHistoryTrips(ctx, db.ListWeatherHistoryTripsParams{FromDay: weatherCivilDate(window.From), ThroughDay: weatherCivilDate(window.Through)})
	if err != nil {
		return nil, fmt.Errorf("failed to list weather trips: %w", err)
	}
	trips := make([]service.WeatherTripSpan, len(rows))
	for i, r := range rows {
		trips[i] = service.WeatherTripSpan{From: r.DepartOn.Time, Through: r.ReturnOn.Time, Name: r.Destination, Latitude: r.Latitude, Longitude: r.Longitude}
	}
	return trips, nil
}

func (s *WeatherHistoryStore) MissingWeatherBuckets(ctx context.Context, scan service.WeatherBucketScan) ([]time.Time, error) {
	buckets, err := s.queries.ListWeatherMissingActivityBuckets(ctx, db.ListWeatherMissingActivityBucketsParams{
		FromDay: weatherCivilDate(scan.From), ThroughDay: weatherCivilDate(scan.Through), PageSize: int32(scan.PageSize),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list missing weather buckets: %w", err)
	}
	starts := make([]time.Time, len(buckets))
	for i, b := range buckets {
		starts[i] = service.WeatherHistoryFloor.AddDate(0, 0, int(b)*14)
	}
	return starts, nil
}

func (s *WeatherHistoryStore) MissingWeatherDays(ctx context.Context, window service.WeatherWindow) ([]time.Time, error) {
	days, err := s.queries.ListWeatherMissingActivityDays(ctx, db.ListWeatherMissingActivityDaysParams{FromDay: weatherCivilDate(window.From), ThroughDay: weatherCivilDate(window.Through)})
	if err != nil {
		return nil, fmt.Errorf("failed to list missing weather days: %w", err)
	}
	return dateTimes(days), nil
}

func (s *WeatherHistoryStore) RecordedWeatherDays(ctx context.Context, window service.WeatherWindow) ([]time.Time, error) {
	days, err := s.queries.ListWeatherRecordedDays(ctx, db.ListWeatherRecordedDaysParams{FromDay: weatherCivilDate(window.From), ThroughDay: weatherCivilDate(window.Through)})
	if err != nil {
		return nil, fmt.Errorf("failed to list recorded weather days: %w", err)
	}
	return dateTimes(days), nil
}

func dateTimes(days []pgtype.Date) []time.Time {
	out := make([]time.Time, len(days))
	for i, d := range days {
		out[i] = d.Time
	}
	return out
}

func (s *WeatherHistoryStore) ReserveWeatherSlot(ctx context.Context, in service.WeatherReservation) (time.Time, error) {
	var next time.Time
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		state, err := q.LockWeatherHistoryBudget(ctx)
		if err != nil {
			return err
		}
		today := weatherCivilDate(in.Now.UTC())
		used := state.UsedToday
		if !state.BudgetDay.Time.Equal(today.Time) {
			used = 0
		}
		switch {
		case in.Now.Before(state.CooldownUntil.Time):
			next = state.CooldownUntil.Time
		case in.Now.Before(state.NextSlotAt.Time):
			next = state.NextSlotAt.Time
		case int(used) >= in.DailyLimit:
			next = today.Time.AddDate(0, 0, 1)
		}
		if !next.IsZero() {
			return nil
		}
		return q.TakeWeatherHistorySlot(ctx, db.TakeWeatherHistorySlotParams{
			NextSlotAt: pgtype.Timestamptz{Time: in.Now.Add(in.Interval), Valid: true}, BudgetDay: today, UsedToday: used + 1,
		})
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to reserve weather history slot: %w", err)
	}
	return next.UTC(), nil
}

func (s *WeatherHistoryStore) CooldownWeather(ctx context.Context, until time.Time) error {
	if err := s.queries.SetWeatherHistoryCooldown(ctx, pgtype.Timestamptz{Time: until, Valid: true}); err != nil {
		return fmt.Errorf("failed to set weather history cooldown: %w", err)
	}
	return nil
}

func (s *WeatherHistoryStore) SaveWeather(ctx context.Context, in service.WeatherSave) (int, error) {
	saved := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		row, err := q.LockWeatherHistoryHome(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to lock weather home: %w", err)
		}
		home := weatherHome(db.GetWeatherHistoryHomeRow(row))
		if home.Generation != in.Generation {
			return nil
		}
		running, err := q.ImportRunning(ctx)
		if err != nil || running {
			return err
		}
		tripRows, err := q.ShareWeatherHistoryTrips(ctx, db.ShareWeatherHistoryTripsParams{FromDay: weatherCivilDate(in.Window.From), ThroughDay: weatherCivilDate(in.Window.Through)})
		if err != nil {
			return fmt.Errorf("failed to lock weather trips: %w", err)
		}
		trips := make([]service.WeatherTripSpan, len(tripRows))
		for i, r := range tripRows {
			trips[i] = service.WeatherTripSpan{From: r.DepartOn.Time, Through: r.ReturnOn.Time, Name: r.Destination, Latitude: r.Latitude, Longitude: r.Longitude}
		}
		for _, w := range in.Rows {
			loc, ok := service.ResolveWeatherLocation(service.WeatherResolveInput{Home: home, Trips: trips, Day: w.Day, DailyDay: in.DailyDay})
			if !ok || !w.Matches(loc) {
				continue
			}
			n, err := q.InsertDayWeather(ctx, dayWeatherParams(w))
			if err != nil {
				return fmt.Errorf("failed to insert day weather: %w", err)
			}
			saved += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("failed to save weather history: %w", err)
	}
	return saved, nil
}
