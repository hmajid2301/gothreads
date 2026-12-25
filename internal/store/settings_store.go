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
	settings := service.Settings{
		AccountEmail:           account.Email,
		Laundry:                service.LaundryThresholds{Default: int(account.LaundryThreshold), ByCategory: map[string]int{}},
		BuilderHideAccessories: true,
		Units:                  service.UnitsMetric,
		MinFit:                 service.FitWearable,
	}

	overrides, err := s.queries.ListCategoryLaundryThresholds(ctx)
	if err != nil {
		return service.Settings{}, fmt.Errorf("failed to list category laundry thresholds: %w", err)
	}
	for _, o := range overrides {
		settings.Laundry.ByCategory[o.Category] = int(o.Threshold)
	}

	row, err := s.queries.GetUserSettings(ctx)
	if err != nil {
		if errors.Is(mapNotFound(err), service.ErrNotFound) {
			return settings, nil
		}
		return service.Settings{}, fmt.Errorf("failed to get user settings: %w", err)
	}

	settings.BuilderHideAccessories = row.BuilderHideAccessories
	settings.Units = service.Units(row.Units)
	settings.MinFit = service.FitLevel(row.MinFit)
	if row.LocationName != nil && row.Latitude != nil && row.Longitude != nil {
		settings.Location = &service.Location{Name: *row.LocationName, Latitude: *row.Latitude, Longitude: *row.Longitude}
		if row.LocationTimezone != nil {
			settings.Location.Timezone = *row.LocationTimezone
		}
	}
	return settings, nil
}

func (s *SettingsStore) SetLocation(ctx context.Context, userID uuid.UUID, loc *service.Location) error {
	params := db.UpsertUserLocationParams{UserID: userID}
	if loc != nil {
		params.LocationName = toPtr(loc.Name)
		params.Latitude = toPtr(loc.Latitude)
		params.Longitude = toPtr(loc.Longitude)
		params.LocationTimezone = optionalString(loc.Timezone)
	}
	if err := s.queries.UpsertUserLocation(ctx, params); err != nil {
		return fmt.Errorf("failed to set user location: %w", err)
	}
	return nil
}

func (s *SettingsStore) LocationTimezone(ctx context.Context) (string, error) {
	tz, err := s.queries.GetLocationTimezone(ctx)
	if err != nil {
		if errors.Is(mapNotFound(err), service.ErrNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("failed to get location timezone: %w", err)
	}
	if tz == nil {
		return "", nil
	}
	return *tz, nil
}

func (s *SettingsStore) FillLocationTimezone(ctx context.Context, loc service.Location) error {
	params := db.FillLocationTimezoneParams{Timezone: &loc.Timezone, Latitude: &loc.Latitude, Longitude: &loc.Longitude}
	if err := s.queries.FillLocationTimezone(ctx, params); err != nil {
		return fmt.Errorf("failed to fill location timezone: %w", err)
	}
	return nil
}

func (s *SettingsStore) SetLaundryThresholds(ctx context.Context, thresholds service.LaundryThresholds) error {
	params := db.SetCurrentUserLaundryThresholdsParams{
		Threshold:          int32(thresholds.Default),
		Categories:         make([]string, 0, len(thresholds.ByCategory)),
		CategoryThresholds: make([]int32, 0, len(thresholds.ByCategory)),
	}
	for category, threshold := range thresholds.ByCategory {
		params.Categories = append(params.Categories, category)
		params.CategoryThresholds = append(params.CategoryThresholds, int32(threshold))
	}
	n, err := s.queries.SetCurrentUserLaundryThresholds(ctx, params)
	if err != nil {
		return fmt.Errorf("failed to set laundry thresholds: %w", err)
	}
	if n == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *SettingsStore) SetBuilderHideAccessories(ctx context.Context, userID uuid.UUID, hide bool) error {
	err := s.queries.UpsertBuilderHideAccessories(ctx, db.UpsertBuilderHideAccessoriesParams{UserID: userID, BuilderHideAccessories: hide})
	if err != nil {
		return fmt.Errorf("failed to set builder hide accessories: %w", err)
	}
	return nil
}

func (s *SettingsStore) SetUnits(ctx context.Context, userID uuid.UUID, u service.Units) error {
	if err := s.queries.UpsertUserUnits(ctx, db.UpsertUserUnitsParams{UserID: userID, Units: string(u)}); err != nil {
		return fmt.Errorf("failed to set units: %w", err)
	}
	return nil
}

func (s *SettingsStore) SetMinFit(ctx context.Context, userID uuid.UUID, level service.FitLevel) error {
	minFit := int16(level) //nolint:gosec // validated 0–5 by the service
	if err := s.queries.UpsertUserMinFit(ctx, db.UpsertUserMinFitParams{UserID: userID, MinFit: minFit}); err != nil {
		return fmt.Errorf("failed to set minimum fit: %w", err)
	}
	return nil
}

func (s *SettingsStore) HomeSentenceOpen(ctx context.Context) (bool, error) {
	open, err := s.queries.GetHomeSentenceOpen(ctx)
	if err != nil {
		if errors.Is(mapNotFound(err), service.ErrNotFound) {
			return true, nil
		}
		return false, fmt.Errorf("failed to get home sentence state: %w", err)
	}
	return open, nil
}

func (s *SettingsStore) SetHomeSentenceOpen(ctx context.Context, userID uuid.UUID, open bool) error {
	if err := s.queries.UpsertHomeSentenceOpen(ctx, db.UpsertHomeSentenceOpenParams{UserID: userID, HomeSentenceOpen: open}); err != nil {
		return fmt.Errorf("failed to set home sentence state: %w", err)
	}
	return nil
}
