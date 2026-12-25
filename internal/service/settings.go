package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrLocationNotFound = errors.New("location not found")
	ErrUnitsInvalid     = errors.New("units invalid")
	ErrInvalidMinFit    = errors.New("invalid minimum fit")
)

type Units string

const (
	UnitsMetric   Units = "metric"
	UnitsImperial Units = "imperial"
)

const (
	NeverWashThreshold  = 0
	MinLaundryThreshold = 1
	MaxLaundryThreshold = 30
)

var ItemCategories = []string{"Tops", "Bottoms", "Shoes", "Outerwear", "Accessories", "Dresses"}

type LaundryThresholds struct {
	Default    int
	ByCategory map[string]int
}

type Location struct {
	Name      string
	Latitude  float64
	Longitude float64
	Timezone  string
}

type Settings struct {
	Location               *Location
	AccountEmail           string
	Laundry                LaundryThresholds
	BuilderHideAccessories bool
	Units                  Units
	MinFit                 FitLevel
}

func (s Settings) DeleteConfirmPhrase() string {
	if s.AccountEmail == "" {
		return AccountDeleteConfirmNoEmail
	}
	return s.AccountEmail
}

type SettingsStore interface {
	GetSettings(ctx context.Context) (Settings, error)
	SetLocation(ctx context.Context, userID uuid.UUID, loc *Location) error
	LocationTimezone(ctx context.Context) (string, error)
	FillLocationTimezone(ctx context.Context, loc Location) error
	SetLaundryThresholds(ctx context.Context, thresholds LaundryThresholds) error
	SetBuilderHideAccessories(ctx context.Context, userID uuid.UUID, hide bool) error
	SetUnits(ctx context.Context, userID uuid.UUID, u Units) error
	SetMinFit(ctx context.Context, userID uuid.UUID, level FitLevel) error
	HomeSentenceOpen(ctx context.Context) (bool, error)
	SetHomeSentenceOpen(ctx context.Context, userID uuid.UUID, open bool) error
}

type Geocoder interface {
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

func (s *SettingsService) SetLaundryThresholds(ctx context.Context, thresholds LaundryThresholds) error {
	if err := s.store.SetLaundryThresholds(ctx, thresholds); err != nil {
		return fmt.Errorf("failed to set laundry thresholds: %w", err)
	}
	return nil
}

func (s *SettingsService) SetBuilderHideAccessories(ctx context.Context, userID uuid.UUID, hide bool) error {
	if err := s.store.SetBuilderHideAccessories(ctx, userID, hide); err != nil {
		return fmt.Errorf("failed to set builder preference: %w", err)
	}
	return nil
}

func (s *SettingsService) HomeSentenceOpen(ctx context.Context) (bool, error) {
	open, err := s.store.HomeSentenceOpen(ctx)
	if err != nil {
		return true, fmt.Errorf("failed to get home sentence state: %w", err)
	}
	return open, nil
}

func (s *SettingsService) SetHomeSentenceOpen(ctx context.Context, userID uuid.UUID, open bool) error {
	if err := s.store.SetHomeSentenceOpen(ctx, userID, open); err != nil {
		return fmt.Errorf("failed to set home sentence state: %w", err)
	}
	return nil
}

func (s *SettingsService) SetUnits(ctx context.Context, userID uuid.UUID, u Units) error {
	if u != UnitsMetric && u != UnitsImperial {
		return fmt.Errorf("%w: %q", ErrUnitsInvalid, u)
	}
	if err := s.store.SetUnits(ctx, userID, u); err != nil {
		return fmt.Errorf("failed to set units: %w", err)
	}
	return nil
}

func (s *SettingsService) SetMinFit(ctx context.Context, userID uuid.UUID, level FitLevel) error {
	if !slices.Contains(MinFitChoices, level) {
		return fmt.Errorf("%w: %d", ErrInvalidMinFit, level)
	}
	if err := s.store.SetMinFit(ctx, userID, level); err != nil {
		return fmt.Errorf("failed to set minimum fit: %w", err)
	}
	return nil
}

func (s *SettingsService) MinFit(ctx context.Context) (FitLevel, error) {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return FitNone, err
	}
	return settings.MinFit, nil
}
