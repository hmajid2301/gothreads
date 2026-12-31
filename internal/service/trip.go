package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrInvalidTripSettings = errors.New("invalid trip settings")
	ErrInvalidTripDay      = errors.New("look date is outside the trip")
	ErrTripConflict        = errors.New("trip plan has changed")
	ErrTripOverlap         = errors.New("trip overlaps another trip")
	ErrTripDayConfirmed    = errors.New("day already has an outfit")
	ErrTripWouldDropLooks  = errors.New("trip dates would drop saved looks")
	ErrEmptyTripOutfit     = errors.New("saved outfit has no pieces")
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
	Location       *Location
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
	s.Depart, s.Return = tripDate(s.Depart), tripDate(s.Return)
	if s.Return.Before(s.Depart) || s.Return.After(s.Depart.AddDate(0, 0, 13)) {
		return TripSettings{}, ErrInvalidTripSettings
	}
	return s, nil
}

func tripDate(date time.Time) time.Time {
	year, month, day := date.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

type TripDay struct {
	Date          time.Time
	Title         string
	ItemIDs       []uuid.UUID
	OutfitItemIDs []uuid.UUID
	Proposed      bool
	OutfitID      uuid.UUID
	Status        OutfitDayStatus
}

type TripPiece struct {
	Item                                Item
	Extra, Worn, Packed, LaundryIgnored bool
}

type TripOverlapError struct{ Destination string }

func (e TripOverlapError) Error() string {
	return fmt.Sprintf("%s: %s", ErrTripOverlap, e.Destination)
}

func (e TripOverlapError) Unwrap() error { return ErrTripOverlap }

type Trip struct {
	OverlapWith   string
	ID            uuid.UUID
	Settings      TripSettings
	Days          []TripDay
	Pieces        []TripPiece
	ReusedOutfits []Outfit
	PlanVersion   int64
}

type UpdateTripSettingsInput struct {
	Owner, TripID   uuid.UUID
	ExpectedVersion int64
	Settings        TripSettings
	AllowDrop       bool
}

type TripPlanEdit struct {
	Owner, TripID   uuid.UUID
	ExpectedVersion int64
}

type SetTripLookInput struct {
	TripPlanEdit
	Day     time.Time
	Title   string
	ItemIDs []uuid.UUID
}

type SetTripOutfitInput struct {
	TripPlanEdit
	Day, Today time.Time
	OutfitID   uuid.UUID
}

type ClearTripDayInput struct {
	TripPlanEdit
	Day time.Time
}

type MoveTripLookInput struct {
	TripPlanEdit
	From, To, Today time.Time
}

type SetTripExtraInput struct {
	TripPlanEdit
	ItemID uuid.UUID
	Extra  bool
}

type TripBatchResult struct{ Added, Skipped int }

type AddTripExtrasInput struct {
	TripPlanEdit
	ItemIDs []uuid.UUID
	Packed  bool
}

type CopyOutfitToDaysInput struct {
	TripPlanEdit
	OutfitID uuid.UUID
	Today    time.Time
	Days     []time.Time
}

type SetTripPackingInput struct {
	Owner, TripID, ItemID uuid.UUID
	Worn, Packed          bool
}

type SetTripPackedInput struct {
	Owner, TripID, ItemID uuid.UUID
	Packed                bool
}

type TripStore interface {
	CreateTrip(context.Context, uuid.UUID, TripSettings) (Trip, error)
	ListTrips(context.Context, uuid.UUID) ([]Trip, error)
	GetTrip(context.Context, uuid.UUID, uuid.UUID) (Trip, error)
	UpdateTripSettings(context.Context, UpdateTripSettingsInput) (Trip, error)
	DeleteTrip(context.Context, uuid.UUID, uuid.UUID) error
	SetTripLook(context.Context, SetTripLookInput) (Trip, error)
	SetTripOutfit(context.Context, SetTripOutfitInput) (Trip, error)
	ClearTripDay(context.Context, ClearTripDayInput) (Trip, error)
	MoveTripLook(context.Context, MoveTripLookInput) (Trip, error)
	SetTripExtra(context.Context, SetTripExtraInput) (Trip, error)
	AddTripExtras(context.Context, AddTripExtrasInput) (Trip, error)
	CopyOutfitToDays(context.Context, CopyOutfitToDaysInput) (Trip, TripBatchResult, error)
	SetTripPacking(context.Context, SetTripPackingInput) (Trip, error)
	SetTripPacked(context.Context, SetTripPackedInput) (Trip, error)
	GetTripDraftJob(ctx context.Context, owner, jobID uuid.UUID) (JobSnapshot, error)
	ListTripDraftWardrobe(ctx context.Context, owner uuid.UUID) ([]Item, error)
	ApplyTripDraft(context.Context, ApplyTripDraftInput) (Trip, error)
	PreviewTripConfirm(context.Context, uuid.UUID, uuid.UUID) ([]TripConfirmPlan, error)
	ConfirmTripDays(context.Context, ConfirmTripDaysInput) (Trip, error)
	GetTripBuilderDraft(context.Context, TripBuilderDay) (uuid.UUID, error)
	SaveTripBuilderDraft(context.Context, TripBuilderSaveInput) (uuid.UUID, error)
	PlanTripBuilderLook(context.Context, TripBuilderSaveInput) (Trip, error)
	CountPlannedWears(context.Context, PlannedWearsInput) (map[uuid.UUID]int, error)
	IgnoreTripLaundry(context.Context, TripIgnoreLaundryInput) (Trip, error)
}

type TripService struct {
	store           TripStore
	jobs            jobLifecycleStore
	draftDispatcher TripDraftDispatcher
	suggester       TripSuggester
	visualReview    TripVisualReview
	logger          *slog.Logger
	geocoder        Geocoder
	minFit          MinFitReader
	wash            TripWashStore
	taste           TastePrompter
	now             func() time.Time
}

func NewTripService(store TripStore) *TripService {
	return &TripService{store: store}
}

func (s *TripService) WithGeocoder(logger *slog.Logger, geocoder Geocoder) *TripService {
	s.logger, s.geocoder = logger, geocoder
	return s
}

func (s *TripService) locate(ctx context.Context, destination string) *Location {
	if s.geocoder == nil {
		return nil
	}
	loc, err := s.geocoder.Geocode(ctx, destination)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to geocode trip destination", slog.String("destination", destination), slog.Any("error", err))
		return nil
	}
	return &Location{Name: destination, Latitude: loc.Latitude, Longitude: loc.Longitude}
}

func (s *TripService) Create(ctx context.Context, owner uuid.UUID, settings TripSettings) (Trip, error) {
	settings, err := normalizeTripSettings(settings)
	if err != nil {
		return Trip{}, err
	}
	settings.Location = s.locate(ctx, settings.Destination)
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
	settings.Location = s.locate(ctx, settings.Destination)
	return s.store.UpdateTripSettings(ctx, UpdateTripSettingsInput{
		Owner: owner, TripID: tripID, ExpectedVersion: expectedVersion, Settings: settings, AllowDrop: allowDrop,
	})
}

func (s *TripService) SetLook(ctx context.Context, owner, tripID uuid.UUID, version int64, day time.Time, title string, itemIDs []uuid.UUID) (Trip, error) {
	return s.store.SetTripLook(ctx, SetTripLookInput{
		TripPlanEdit: TripPlanEdit{Owner: owner, TripID: tripID, ExpectedVersion: version},
		Day:          tripDate(day), Title: title, ItemIDs: itemIDs,
	})
}

func (s *TripService) SetLookFromOutfit(ctx context.Context, input SetTripOutfitInput) (Trip, error) {
	input.Day, input.Today = tripDate(input.Day), tripDate(input.Today)
	return s.store.SetTripOutfit(ctx, input)
}

func (s *TripService) ClearTripDay(ctx context.Context, input ClearTripDayInput) (Trip, error) {
	input.Day = tripDate(input.Day)
	return s.store.ClearTripDay(ctx, input)
}

func (s *TripService) MoveLook(ctx context.Context, input MoveTripLookInput) (Trip, error) {
	input.From, input.To, input.Today = tripDate(input.From), tripDate(input.To), tripDate(input.Today)
	return s.store.MoveTripLook(ctx, input)
}

func (s *TripService) SetExtra(ctx context.Context, owner, tripID uuid.UUID, version int64, itemID uuid.UUID, extra bool) (Trip, error) {
	return s.store.SetTripExtra(ctx, SetTripExtraInput{
		TripPlanEdit: TripPlanEdit{Owner: owner, TripID: tripID, ExpectedVersion: version},
		ItemID:       itemID, Extra: extra,
	})
}

func (s *TripService) AddTripExtras(ctx context.Context, input AddTripExtrasInput) (Trip, error) {
	return s.store.AddTripExtras(ctx, input)
}

func (s *TripService) CopyOutfitToDays(ctx context.Context, input CopyOutfitToDaysInput) (Trip, TripBatchResult, error) {
	seen := make(map[time.Time]bool, len(input.Days))
	days := make([]time.Time, 0, len(input.Days))
	for _, day := range input.Days {
		day = tripDate(day)
		if !seen[day] {
			seen[day] = true
			days = append(days, day)
		}
	}
	input.Days = days
	input.Today = tripDate(input.Today)
	return s.store.CopyOutfitToDays(ctx, input)
}

func (s *TripService) SetPacking(ctx context.Context, owner, tripID, itemID uuid.UUID, worn, packed bool) (Trip, error) {
	return s.store.SetTripPacking(ctx, SetTripPackingInput{Owner: owner, TripID: tripID, ItemID: itemID, Worn: worn, Packed: packed && !worn})
}

func (s *TripService) SetPacked(ctx context.Context, input SetTripPackedInput) (Trip, error) {
	return s.store.SetTripPacked(ctx, input)
}

func (s *TripService) Delete(ctx context.Context, owner, tripID uuid.UUID) error {
	return s.store.DeleteTrip(ctx, owner, tripID)
}
