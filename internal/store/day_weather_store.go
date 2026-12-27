package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type DayWeatherStore struct {
	queries *db.Queries
}

func NewDayWeatherStore(pool *pgxpool.Pool) *DayWeatherStore {
	return &DayWeatherStore{queries: db.New(pool)}
}

func (s *DayWeatherStore) InsertDayWeather(ctx context.Context, w service.RecordedWeather) error {
	return insertDayWeather(ctx, s.queries, w)
}

func insertDayWeather(ctx context.Context, q *db.Queries, w service.RecordedWeather) error {
	_, err := q.InsertDayWeather(ctx, dayWeatherParams(w))
	if err != nil {
		return fmt.Errorf("failed to insert day weather: %w", err)
	}
	return nil
}

func dayWeatherParams(w service.RecordedWeather) db.InsertDayWeatherParams {
	return db.InsertDayWeatherParams{
		UserID: w.UserID, Day: weatherCivilDate(w.Day), TempMinC: w.TempMinC, TempMaxC: w.TempMaxC,
		PrecipitationMm: w.PrecipitationMM, WeatherCode: w.WeatherCode, Latitude: w.Latitude,
		Longitude: w.Longitude, Timezone: w.Timezone, LocationName: w.LocationName,
		LocationBasis: string(w.LocationBasis), Source: string(w.Source),
	}
}

func (s *DayWeatherStore) ListDayWeatherByDays(ctx context.Context, in service.WeatherDaysInput) ([]service.RecordedWeather, error) {
	if len(in.Days) == 0 {
		return nil, nil
	}
	dates := make([]pgtype.Date, len(in.Days))
	for i, day := range in.Days {
		dates[i] = weatherCivilDate(day)
	}
	rows, err := s.queries.ListDayWeatherByDays(ctx, db.ListDayWeatherByDaysParams{UserID: in.UserID, Days: dates})
	if err != nil {
		return nil, fmt.Errorf("failed to list weather by days: %w", err)
	}
	return recordedWeatherRows(rows), nil
}

func (s *DayWeatherStore) ListDayWeatherInRange(ctx context.Context, in service.WeatherRangeInput) ([]service.RecordedWeather, error) {
	rows, err := s.queries.ListDayWeatherInRange(ctx, db.ListDayWeatherInRangeParams{
		UserID: in.UserID, FromDay: weatherCivilDate(in.From), ThroughDay: weatherCivilDate(in.Through),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list weather in range: %w", err)
	}
	return recordedWeatherRows(rows), nil
}

func weatherCivilDate(day time.Time) pgtype.Date {
	y, m, d := day.Date()
	return pgtype.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), Valid: true}
}

func recordedWeatherRows(rows []db.DayWeather) []service.RecordedWeather {
	out := make([]service.RecordedWeather, len(rows))
	for i, r := range rows {
		out[i] = service.RecordedWeather{
			UserID: r.UserID, Day: r.Day.Time, TempMinC: r.TempMinC, TempMaxC: r.TempMaxC,
			PrecipitationMM: r.PrecipitationMm, WeatherCode: r.WeatherCode, Latitude: r.Latitude,
			Longitude: r.Longitude, Timezone: r.Timezone, LocationName: r.LocationName,
			LocationBasis: service.WeatherLocationBasis(r.LocationBasis), Source: service.WeatherSource(r.Source),
			FetchedAt: timeFromTimestamptz(r.FetchedAt),
		}
	}
	return out
}
