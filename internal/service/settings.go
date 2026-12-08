package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"
)

// ErrLocationNotFound means geocoding found no place matching the query.
var ErrLocationNotFound = errors.New("location not found")

// Location is a geocoded place used for weather lookups.
type Location struct {
	Name      string
	Latitude  float64
	Longitude float64
}

// Settings are the current user's preferences. Location is nil when unset.
type Settings struct {
	Location *Location
}

type SettingsStore interface {
	// GetSettings returns zero Settings when the user has none saved.
	GetSettings(ctx context.Context) (Settings, error)
	// SetLocation saves loc, or clears it when loc is nil.
	SetLocation(ctx context.Context, userID uuid.UUID, loc *Location) error
}

type Geocoder interface {
	// Geocode returns the best match for query, or ErrLocationNotFound.
	Geocode(ctx context.Context, query string) (Location, error)
}

type SettingsService struct {
	store    SettingsStore
	geocoder Geocoder
}

func NewSettingsService(store SettingsStore, geocoder Geocoder) *SettingsService {
	return &SettingsService{store: store, geocoder: geocoder}
}

func (s *SettingsService) GetSettings(ctx context.Context) (Settings, error) {
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return Settings{}, fmt.Errorf("failed to get settings: %w", err)
	}
	return settings, nil
}

// SetLocation geocodes query once and saves the top match. It returns
// ErrLocationNotFound when nothing matches, leaving any saved location as is.
func (s *SettingsService) SetLocation(ctx context.Context, userID uuid.UUID, query string) (Location, error) {
	loc, err := s.geocoder.Geocode(ctx, strings.TrimSpace(query))
	if err != nil {
		if errors.Is(err, ErrLocationNotFound) {
			return Location{}, ErrLocationNotFound
		}
		return Location{}, fmt.Errorf("failed to geocode location: %w", err)
	}
	if err := s.store.SetLocation(ctx, userID, &loc); err != nil {
		return Location{}, fmt.Errorf("failed to save location: %w", err)
	}
	return loc, nil
}

func (s *SettingsService) ClearLocation(ctx context.Context, userID uuid.UUID) error {
	if err := s.store.SetLocation(ctx, userID, nil); err != nil {
		return fmt.Errorf("failed to clear location: %w", err)
	}
	return nil
}
