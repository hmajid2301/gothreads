package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrInvalidTripSettings = errors.New("invalid trip settings")
	ErrTripConflict        = errors.New("trip plan has changed")
	ErrTripWouldDropLooks  = errors.New("trip dates would drop saved looks")
)

type TripBag string

const (
	TripBagPersonalItem TripBag = "personal_item"
	TripBagCarryOn      TripBag = "carry_on"
	TripBagChecked      TripBag = "checked"
)

type TripSettings struct {
	Destination    string
	Depart, Return time.Time
	Bag            TripBag
	ShoeCap        *int
	Prompt         string
}

func (s TripSettings) EffectiveShoeCap() int {
	if s.ShoeCap != nil {
		return *s.ShoeCap
	}
	if s.Bag == TripBagPersonalItem {
		return 1
	}
	return 2
}

func normalizeTripSettings(s TripSettings) (TripSettings, error) {
	s.Destination = strings.TrimSpace(s.Destination)
	if s.Destination == "" || s.Depart.IsZero() || s.Return.IsZero() || (s.ShoeCap != nil && *s.ShoeCap <= 0) {
		return TripSettings{}, ErrInvalidTripSettings
	}
	switch s.Bag {
	case TripBagPersonalItem, TripBagCarryOn, TripBagChecked:
	default:
		return TripSettings{}, ErrInvalidTripSettings
	}
	year, month, day := s.Depart.Date()
	s.Depart = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	year, month, day = s.Return.Date()
	s.Return = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if s.Return.Before(s.Depart) || s.Return.After(s.Depart.AddDate(0, 0, 13)) {
		return TripSettings{}, ErrInvalidTripSettings
	}
	return s, nil
}

type TripDay struct {
	Date    time.Time
	Title   string
	ItemIDs []uuid.UUID
}

type TripPiece struct {
	Item                Item
	Extra, Worn, Packed bool
}

type Trip struct {
	ID          uuid.UUID
	Settings    TripSettings
	Days        []TripDay
	Pieces      []TripPiece
	PlanVersion int64
}

type UpdateTripSettingsInput struct {
	Owner, TripID   uuid.UUID
	ExpectedVersion int64
	Settings        TripSettings
	AllowDrop       bool
}

type TripStore interface {
	CreateTrip(context.Context, uuid.UUID, TripSettings) (Trip, error)
	ListTrips(context.Context, uuid.UUID) ([]Trip, error)
	GetTrip(context.Context, uuid.UUID, uuid.UUID) (Trip, error)
	UpdateTripSettings(context.Context, UpdateTripSettingsInput) (Trip, error)
	DeleteTrip(context.Context, uuid.UUID, uuid.UUID) error
}

type TripService struct {
	store TripStore
}

func NewTripService(store TripStore) *TripService {
	return &TripService{store: store}
}

func (s *TripService) Create(ctx context.Context, owner uuid.UUID, settings TripSettings) (Trip, error) {
	settings, err := normalizeTripSettings(settings)
	if err != nil {
		return Trip{}, err
	}
	return s.store.CreateTrip(ctx, owner, settings)
}

func (s *TripService) List(ctx context.Context, owner uuid.UUID) ([]Trip, error) {
	return s.store.ListTrips(ctx, owner)
}

func (s *TripService) Get(ctx context.Context, owner, tripID uuid.UUID) (Trip, error) {
	return s.store.GetTrip(ctx, owner, tripID)
}

func (s *TripService) UpdateSettings(ctx context.Context, owner, tripID uuid.UUID, expectedVersion int64, settings TripSettings, allowDrop bool) (Trip, error) {
	settings, err := normalizeTripSettings(settings)
	if err != nil {
		return Trip{}, err
	}
	return s.store.UpdateTripSettings(ctx, UpdateTripSettingsInput{
		Owner: owner, TripID: tripID, ExpectedVersion: expectedVersion, Settings: settings, AllowDrop: allowDrop,
	})
}

func (s *TripService) Delete(ctx context.Context, owner, tripID uuid.UUID) error {
	return s.store.DeleteTrip(ctx, owner, tripID)
}
