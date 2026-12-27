package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *DayWeatherStore) LatestColdWear(ctx context.Context, in service.ColdWearInput) (*service.ColdWearMatch, error) {
	row, err := s.queries.LatestColdWear(ctx, db.LatestColdWearParams{
		UserID: in.UserID, Today: weatherCivilDate(in.Today), TargetLowC: in.TargetLowC,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select latest cold wear: %w", err)
	}
	return &service.ColdWearMatch{
		Day: row.Day.Time, LowC: row.TempMinC, Basis: service.WeatherLocationBasis(row.LocationBasis), ItemIDs: row.ItemIds,
	}, nil
}
