package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/imageprocessing"
)

var (
	ErrFutureDay         = errors.New("day is in the future")
	ErrOutfitDayNotFound = errors.New("no planned outfit for day")
	ErrOutfitDayNotWorn  = errors.New("outfit day is not logged as worn")
)

type OutfitDayStatus string

const (
	OutfitDayPlanned OutfitDayStatus = "planned"
	OutfitDayWorn    OutfitDayStatus = "worn"
)

type OutfitDay struct {
	ID            uuid.UUID
	Label         string
	OutfitCover   string
	Day           time.Time
	OutfitID      uuid.UUID
	OutfitName    string
	OutfitUnsaved bool
	Status        OutfitDayStatus
	Items         []Item
	Cover         string
	Occasions     []Occasion
	OutfitTags    []string
	Main          bool
}

var indoorOccasions = []string{"sleep", "lounge"}

func (d OutfitDay) Indoors() bool {
	indoor := func(name string) bool {
		return slices.ContainsFunc(indoorOccasions, func(o string) bool { return strings.EqualFold(o, strings.TrimSpace(name)) })
	}
	return slices.ContainsFunc(d.Occasions, func(o Occasion) bool { return indoor(o.Name) }) || slices.ContainsFunc(d.OutfitTags, indoor)
}

type EntryRef struct {
	Day time.Time
	ID  uuid.UUID
}

type SetOutfitDayParams struct {
	Day            time.Time
	OutfitID       uuid.UUID
	Status         OutfitDayStatus
	EntryID        uuid.UUID
	Label          *string
	Append         bool
	IdempotencyKey uuid.UUID
}

type ConfirmCalendarEntryInput struct {
	Ref            EntryRef
	IdempotencyKey uuid.UUID
}

type SetEntryPiecesInput struct {
	Ref     EntryRef
	ItemIDs []uuid.UUID
}

type SetCalendarEntryPiecesInput struct {
	Ref     EntryRef
	ItemIDs []uuid.UUID
	Name    string
}

type AddCalendarPiecesInput struct {
	Owner       uuid.UUID
	Day         time.Time
	Status      OutfitDayStatus
	ItemIDs     []uuid.UUID
	Name        string
	Tags        []string
	OccasionIDs []uuid.UUID
}

type SetCalendarEntryOccasionsInput struct {
	Ref         EntryRef
	OccasionIDs []uuid.UUID
}

type SetCalendarEntryPhotoInput struct {
	Ref      EntryRef
	PhotoURL string
}

type CalendarStore interface {
	ListOutfitDays(ctx context.Context, from, to time.Time) ([]OutfitDay, error)
	SetOutfitDay(ctx context.Context, params SetOutfitDayParams) (OutfitDay, error)
	ConfirmOutfitDay(ctx context.Context, day time.Time) (OutfitDay, error)
	ClearOutfitDay(ctx context.Context, day time.Time) error
	SetOutfitDayPhoto(ctx context.Context, day time.Time, photoURL string) error
	ClearOutfitDayPhoto(ctx context.Context, day time.Time) error
	SetOutfitDayOccasions(ctx context.Context, day time.Time, occasionIDs []uuid.UUID) error
	ConfirmCalendarEntry(ctx context.Context, in ConfirmCalendarEntryInput) (OutfitDay, error)
	ClearCalendarEntry(ctx context.Context, ref EntryRef) error
	UnlogCalendarEntry(ctx context.Context, ref EntryRef) (UnlogOutcome, error)
	SetCalendarEntryPieces(ctx context.Context, in SetCalendarEntryPiecesInput) (OutfitDay, error)
	SetCalendarEntryOccasions(ctx context.Context, in SetCalendarEntryOccasionsInput) error
	SetCalendarEntryPhoto(ctx context.Context, in SetCalendarEntryPhotoInput) error
	ClearCalendarEntryPhoto(ctx context.Context, ref EntryRef) error
	SetCalendarEntryMain(ctx context.Context, ref EntryRef) error
	AddCalendarPieces(ctx context.Context, in AddCalendarPiecesInput) (OutfitDay, error)
}

type CalendarService struct {
	store  CalendarStore
	photos ImageStorage
	items  ItemLister
}

func NewCalendarService(store CalendarStore) *CalendarService {
	return &CalendarService{store: store}
}

func (s *CalendarService) WithItems(items ItemLister) *CalendarService {
	s.items = items
	return s
}

func (s *CalendarService) WithPhotoStorage(photos ImageStorage) *CalendarService {
	s.photos = photos
	return s
}

func (s *CalendarService) ListRange(ctx context.Context, from, to time.Time) ([]OutfitDay, error) {
	days, err := s.store.ListOutfitDays(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit days: %w", err)
	}
	markMain(days)
	return days, nil
}

// The store lists each day's main entry first.
func markMain(days []OutfitDay) {
	for i := range days {
		days[i].Main = i == 0 || !days[i-1].Day.Equal(days[i].Day)
	}
}

func (s *CalendarService) MakeMain(ctx context.Context, ref EntryRef) error {
	if ref.ID == uuid.Nil {
		return ErrOutfitDayNotFound
	}
	if err := s.store.SetCalendarEntryMain(ctx, ref); err != nil {
		return fmt.Errorf("failed to make calendar entry main: %w", calendarEntryError(err))
	}
	return nil
}

func (s *CalendarService) GetDay(ctx context.Context, day time.Time) (*OutfitDay, error) {
	days, err := s.ListRange(ctx, day, day)
	if err != nil {
		return nil, fmt.Errorf("failed to get outfit day: %w", err)
	}
	if len(days) == 0 {
		return nil, nil
	}
	return &days[0], nil
}

func (s *CalendarService) GetEntries(ctx context.Context, day time.Time) ([]OutfitDay, error) {
	return s.ListRange(ctx, day, day)
}

func (s *CalendarService) GetEntry(ctx context.Context, ref EntryRef) (*OutfitDay, error) {
	entries, err := s.GetEntries(ctx, ref.Day)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.ID == ref.ID {
			return &entry, nil
		}
	}
	return nil, ErrOutfitDayNotFound
}

type CalendarSetEntryInput struct {
	Ref            EntryRef
	Today          time.Time
	OutfitID       uuid.UUID
	Label          *string
	Append         bool
	IdempotencyKey uuid.UUID
}

func (s *CalendarService) SetEntry(ctx context.Context, in CalendarSetEntryInput) (OutfitDay, error) {
	if in.Ref.ID != uuid.Nil {
		if _, err := s.GetEntry(ctx, in.Ref); err != nil {
			return OutfitDay{}, err
		}
	}
	od, err := s.store.SetOutfitDay(ctx, SetOutfitDayParams{
		Day: in.Ref.Day, EntryID: in.Ref.ID, OutfitID: in.OutfitID, Status: OutfitDayStatusForDate(in.Ref.Day, in.Today), Label: in.Label, Append: in.Append,
		IdempotencyKey: in.IdempotencyKey,
	})
	if errors.Is(err, ErrNotFound) {
		return OutfitDay{}, ErrOutfitNotFound
	}
	if err != nil {
		return OutfitDay{}, fmt.Errorf("failed to save calendar entry: %w", err)
	}
	return od, nil
}

type ConfirmEntryInput struct {
	Ref            EntryRef
	Today          time.Time
	IdempotencyKey uuid.UUID
}

func (s *CalendarService) ConfirmEntry(ctx context.Context, in ConfirmEntryInput) (OutfitDay, error) {
	if in.Ref.Day.After(in.Today) {
		return OutfitDay{}, ErrFutureDay
	}
	od, err := s.store.ConfirmCalendarEntry(ctx, ConfirmCalendarEntryInput{Ref: in.Ref, IdempotencyKey: in.IdempotencyKey})
	return od, calendarEntryError(err)
}

func (s *CalendarService) ClearEntry(ctx context.Context, ref EntryRef) error {
	return calendarEntryError(s.store.ClearCalendarEntry(ctx, ref))
}

func (s *CalendarService) ClearOutfitFromDay(ctx context.Context, day time.Time, outfitID uuid.UUID) error {
	entries, err := s.GetEntries(ctx, day)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.OutfitID == outfitID {
			return s.ClearEntry(ctx, EntryRef{Day: day, ID: entry.ID})
		}
	}
	return ErrOutfitDayNotFound
}

type UnlogOutcome int

const (
	UnlogBackToPlanned UnlogOutcome = iota + 1
	UnlogRemoved
)

func (s *CalendarService) UnlogEntry(ctx context.Context, ref EntryRef) (UnlogOutcome, error) {
	outcome, err := s.store.UnlogCalendarEntry(ctx, ref)
	return outcome, calendarEntryError(err)
}

func (s *CalendarService) SetEntryPieces(ctx context.Context, in SetEntryPiecesInput) (OutfitDay, error) {
	ids := nonNilUniqueIDs(in.ItemIDs)
	if len(ids) == 0 {
		return OutfitDay{}, ErrInvalidOutfit
	}
	items, err := s.items.ListItemsByID(ctx, ids)
	if err != nil {
		return OutfitDay{}, fmt.Errorf("failed to list pieces: %w", err)
	}
	if len(items) != len(ids) {
		return OutfitDay{}, ErrOutfitDayNotFound
	}
	od, err := s.store.SetCalendarEntryPieces(ctx, SetCalendarEntryPiecesInput{Ref: in.Ref, ItemIDs: ids, Name: DefaultOutfitName(items)})
	return od, calendarEntryError(err)
}

type AddPiecesInput struct {
	Owner     uuid.UUID
	Day       time.Time
	Today     time.Time
	ItemIDs   []uuid.UUID
	Occasions []Occasion
}

// Pieces land on the day as an unsaved outfit, reusing any outfit with exactly those items.
func (s *CalendarService) AddPieces(ctx context.Context, in AddPiecesInput) (OutfitDay, error) {
	ids := nonNilUniqueIDs(in.ItemIDs)
	if len(ids) == 0 {
		return OutfitDay{}, ErrInvalidOutfit
	}
	items, err := s.items.ListItemsByID(ctx, ids)
	if err != nil {
		return OutfitDay{}, fmt.Errorf("failed to list pieces: %w", err)
	}
	if len(items) != len(ids) {
		return OutfitDay{}, ErrOutfitNotFound
	}
	occasionIDs := make([]uuid.UUID, 0, len(in.Occasions))
	tags := make([]string, 0, len(in.Occasions))
	for _, o := range in.Occasions {
		occasionIDs = append(occasionIDs, o.ID)
		tags = append(tags, strings.ToLower(o.Name))
	}
	od, err := s.store.AddCalendarPieces(ctx, AddCalendarPiecesInput{
		Owner: in.Owner, Day: in.Day, Status: OutfitDayStatusForDate(in.Day, in.Today), ItemIDs: ids,
		Name: DefaultOutfitName(items), Tags: tags, OccasionIDs: nonNilUniqueIDs(occasionIDs),
	})
	if errors.Is(err, ErrNotFound) {
		return OutfitDay{}, ErrOutfitNotFound
	}
	if err != nil {
		return OutfitDay{}, fmt.Errorf("failed to add pieces to calendar: %w", err)
	}
	return od, nil
}

func (s *CalendarService) SetEntryOccasions(ctx context.Context, in SetCalendarEntryOccasionsInput) (OutfitDay, error) {
	in.OccasionIDs = nonNilUniqueIDs(in.OccasionIDs)
	if err := s.store.SetCalendarEntryOccasions(ctx, in); err != nil {
		return OutfitDay{}, calendarEntryError(err)
	}
	od, err := s.GetEntry(ctx, in.Ref)
	if err != nil {
		return OutfitDay{}, err
	}
	return *od, nil
}

func calendarEntryError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrOutfitDayNotFound
	}
	return err
}

func OutfitDayStatusForDate(day, today time.Time) OutfitDayStatus {
	if day.After(today) {
		return OutfitDayPlanned
	}
	return OutfitDayWorn
}

func (s *CalendarService) SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (OutfitDay, error) {
	return s.setOutfitDay(ctx, SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: OutfitDayStatusForDate(day, today), Append: true})
}

func (s *CalendarService) ReplaceOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (OutfitDay, error) {
	return s.setOutfitDay(ctx, SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: OutfitDayStatusForDate(day, today)})
}

func (s *CalendarService) setOutfitDay(ctx context.Context, params SetOutfitDayParams) (OutfitDay, error) {
	od, err := s.store.SetOutfitDay(ctx, params)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return OutfitDay{}, ErrOutfitNotFound
		}
		return OutfitDay{}, fmt.Errorf("failed to set outfit day: %w", err)
	}
	return od, nil
}

func (s *CalendarService) ConfirmOutfitDay(ctx context.Context, day, today time.Time) (OutfitDay, error) {
	if day.After(today) {
		return OutfitDay{}, ErrFutureDay
	}
	od, err := s.store.ConfirmOutfitDay(ctx, day)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return OutfitDay{}, ErrOutfitDayNotFound
		}
		return OutfitDay{}, fmt.Errorf("failed to confirm outfit day: %w", err)
	}
	return od, nil
}

func (s *CalendarService) SetDayOccasions(ctx context.Context, day time.Time, occasionIDs []uuid.UUID) (OutfitDay, error) {
	if err := s.store.SetOutfitDayOccasions(ctx, day, nonNilUniqueIDs(occasionIDs)); err != nil {
		if errors.Is(err, ErrNotFound) {
			return OutfitDay{}, ErrOutfitDayNotFound
		}
		return OutfitDay{}, fmt.Errorf("failed to set day occasions: %w", err)
	}
	od, err := s.GetDay(ctx, day)
	if err != nil {
		return OutfitDay{}, err
	}
	if od == nil {
		return OutfitDay{}, ErrOutfitDayNotFound
	}
	return *od, nil
}

func (s *CalendarService) ClearOutfitDay(ctx context.Context, day time.Time) error {
	if err := s.store.ClearOutfitDay(ctx, day); err != nil {
		return fmt.Errorf("failed to clear outfit day: %w", err)
	}
	return nil
}

type UploadCalendarEntryPhotoInput struct {
	Ref       EntryRef
	UserID    uuid.UUID
	ImageData []byte
}

func (s *CalendarService) SetOutfitDayPhoto(ctx context.Context, userID uuid.UUID, day time.Time, imageData []byte) error {
	return s.SetEntryPhoto(ctx, UploadCalendarEntryPhotoInput{Ref: EntryRef{Day: day}, UserID: userID, ImageData: imageData})
}

func (s *CalendarService) SetEntryPhoto(ctx context.Context, in UploadCalendarEntryPhotoInput) error {
	if s.photos == nil {
		return errors.New("photo storage unavailable")
	}

	processed, err := imageprocessing.ProcessImage(in.ImageData)
	if err != nil {
		return fmt.Errorf("failed to process day photo: %w", err)
	}

	media := imageprocessing.DetectMedia(processed)
	key := CalendarPhotoKey(in.Ref.Day, media.Extension)
	if err := s.photos.UploadImage(ctx, in.UserID, processed, key, media.ContentType); err != nil {
		return fmt.Errorf("failed to upload day photo: %w", err)
	}

	if err := s.saveEntryPhoto(ctx, SetCalendarEntryPhotoInput{Ref: in.Ref, PhotoURL: imageProxyURL(key)}); err != nil {
		_ = s.photos.DeleteImage(ctx, key)
		if errors.Is(err, ErrNotFound) {
			return ErrOutfitDayNotFound
		}
		return fmt.Errorf("failed to set day photo: %w", err)
	}
	return nil
}

func (s *CalendarService) saveEntryPhoto(ctx context.Context, in SetCalendarEntryPhotoInput) error {
	if in.Ref.ID == uuid.Nil {
		return s.store.SetOutfitDayPhoto(ctx, in.Ref.Day, in.PhotoURL)
	}
	return s.store.SetCalendarEntryPhoto(ctx, in)
}

func (s *CalendarService) ClearOutfitDayPhoto(ctx context.Context, day time.Time) error {
	return s.ClearEntryPhoto(ctx, EntryRef{Day: day})
}

func (s *CalendarService) ClearEntryPhoto(ctx context.Context, ref EntryRef) error {
	current, err := s.photoEntry(ctx, ref)
	if err != nil {
		return err
	}
	if current == nil || current.Cover == "" {
		return nil
	}
	if ref.ID == uuid.Nil {
		err = s.store.ClearOutfitDayPhoto(ctx, ref.Day)
	} else {
		err = s.store.ClearCalendarEntryPhoto(ctx, ref)
	}
	if err != nil {
		return fmt.Errorf("failed to clear day photo: %w", calendarEntryError(err))
	}
	return nil
}

func (s *CalendarService) photoEntry(ctx context.Context, ref EntryRef) (*OutfitDay, error) {
	if ref.ID == uuid.Nil {
		return s.GetDay(ctx, ref.Day)
	}
	return s.GetEntry(ctx, ref)
}

func nonNilUniqueIDs(in []uuid.UUID) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if id != uuid.Nil && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}
