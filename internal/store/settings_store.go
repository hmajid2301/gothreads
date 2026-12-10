package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type SettingsStore struct {
	queries *db.Queries
}

func NewSettingsStore(queries *db.Queries) *SettingsStore {
	return &SettingsStore{queries: queries}
}

func (s *SettingsStore) GetSettings(ctx context.Context) (service.Settings, error) {
	account, err := s.queries.GetCurrentUserAccount(ctx)
	if err != nil && !errors.Is(mapNotFound(err), service.ErrNotFound) {
		return service.Settings{}, fmt.Errorf("failed to get account: %w", err)
	}
	settings := service.Settings{AccountEmail: account.Email, LaundryThreshold: int(account.LaundryThreshold)}

	row, err := s.queries.GetUserSettings(ctx)
	if err != nil {
		if errors.Is(mapNotFound(err), service.ErrNotFound) {
			return settings, nil
		}
		return service.Settings{}, fmt.Errorf("failed to get user settings: %w", err)
	}

	if row.LocationName != nil && row.Latitude != nil && row.Longitude != nil {
		settings.Location = &service.Location{Name: *row.LocationName, Latitude: *row.Latitude, Longitude: *row.Longitude}
	}
	return settings, nil
}

func (s *SettingsStore) SetLocation(ctx context.Context, userID uuid.UUID, loc *service.Location) error {
	params := db.UpsertUserLocationParams{UserID: userID}
	if loc != nil {
		params.LocationName = toPtr(loc.Name)
		params.Latitude = toPtr(loc.Latitude)
		params.Longitude = toPtr(loc.Longitude)
	}
	if err := s.queries.UpsertUserLocation(ctx, params); err != nil {
		return fmt.Errorf("failed to set user location: %w", err)
	}
	return nil
}

func (s *SettingsStore) SetLaundryThreshold(ctx context.Context, threshold int) error {
	n, err := s.queries.SetCurrentUserLaundryThreshold(ctx, int32(threshold))
	if err != nil {
		return fmt.Errorf("failed to set laundry threshold: %w", err)
	}
	if n == 0 {
		return service.ErrNotFound
	}
	return nil
}
