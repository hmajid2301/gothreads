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
)

type OutfitDayStatus string

const (
	OutfitDayPlanned OutfitDayStatus = "planned"
	OutfitDayWorn    OutfitDayStatus = "worn"
)

type OutfitDay struct {
	ID          uuid.UUID
	Label       string
	OutfitCover string
	Day         time.Time
	OutfitID    uuid.UUID
	OutfitName  string
	Status      OutfitDayStatus
	Items       []Item
	Cover       string
	Swapped     bool
	Occasions   []Occasion
}

type EntryRef struct {
	Day time.Time
	ID  uuid.UUID
}

type SetOutfitDayParams struct {
	Day      time.Time
	OutfitID uuid.UUID
	Status   OutfitDayStatus
	EntryID  uuid.UUID
	Label    *string
	Append   bool
}

type SetCalendarEntryItemsInput struct {
	Ref     EntryRef
	ItemIDs []uuid.UUID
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
	SetOutfitDayItems(ctx context.Context, day time.Time, itemIDs []uuid.UUID) (OutfitDay, error)
	SetOutfitDayPhoto(ctx context.Context, day time.Time, photoURL string) error
	ClearOutfitDayPhoto(ctx context.Context, day time.Time) error
	SetOutfitDayOccasions(ctx context.Context, day time.Time, occasionIDs []uuid.UUID) error
}

type CalendarService struct {
	store  CalendarStore
	photos ImageStorage
}

func NewCalendarService(store CalendarStore) *CalendarService {
	return &CalendarService{store: store}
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
	return days, nil
}

func (s *CalendarService) GetDay(ctx context.Context, day time.Time) (*OutfitDay, error) {
	days, err := s.store.ListOutfitDays(ctx, day, day)
	if err != nil {
		return nil, fmt.Errorf("failed to get outfit day: %w", err)
	}
	if len(days) == 0 {
		return nil, nil
	}
	return &days[0], nil
}

func OutfitDayStatusForDate(day, today time.Time) OutfitDayStatus {
	if day.After(today) {
		return OutfitDayPlanned
	}
	return OutfitDayWorn
}

func (s *CalendarService) SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (OutfitDay, error) {
	od, err := s.store.SetOutfitDay(ctx, SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: OutfitDayStatusForDate(day, today)})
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

func (s *CalendarService) SetDayItems(ctx context.Context, day time.Time, itemIDs []uuid.UUID) (OutfitDay, error) {
	od, err := s.store.SetOutfitDayItems(ctx, day, nonNilUniqueIDs(itemIDs))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return OutfitDay{}, ErrOutfitDayNotFound
		}
		return OutfitDay{}, fmt.Errorf("failed to set day items: %w", err)
	}
	return od, nil
}

func (s *CalendarService) ClearOutfitDay(ctx context.Context, day time.Time) error {
	if err := s.store.ClearOutfitDay(ctx, day); err != nil {
		return fmt.Errorf("failed to clear outfit day: %w", err)
	}
	return nil
}

func (s *CalendarService) SetOutfitDayPhoto(ctx context.Context, userID uuid.UUID, day time.Time, imageData []byte) error {
	if s.photos == nil {
		return errors.New("photo storage unavailable")
	}

	processed, err := imageprocessing.ProcessImage(imageData)
	if err != nil {
		return fmt.Errorf("failed to process day photo: %w", err)
	}

	media := imageprocessing.DetectMedia(processed)
	key := fmt.Sprintf("outfit-days/%s/%s%s", day.Format(time.DateOnly), uuid.Must(uuid.NewV7()).String(), media.Extension)
	if err := s.photos.UploadImage(ctx, userID, processed, key, media.ContentType); err != nil {
		return fmt.Errorf("failed to upload day photo: %w", err)
	}

	if err := s.store.SetOutfitDayPhoto(ctx, day, imageProxyURL(key)); err != nil {
		_ = s.photos.DeleteImage(ctx, key)
		if errors.Is(err, ErrNotFound) {
			return ErrOutfitDayNotFound
		}
		return fmt.Errorf("failed to set day photo: %w", err)
	}
	return nil
}

func (s *CalendarService) ClearOutfitDayPhoto(ctx context.Context, day time.Time) error {
	current, err := s.GetDay(ctx, day)
	if err != nil {
		return err
	}
	if current == nil || current.Cover == "" {
		return nil
	}
	if err := s.store.ClearOutfitDayPhoto(ctx, day); err != nil {
		return fmt.Errorf("failed to clear day photo: %w", err)
	}
	if s.photos != nil {
		if key, ok := strings.CutPrefix(current.Cover, imageProxyURL("")); ok && key != "" {
			_ = s.photos.DeleteImage(ctx, key)
		}
	}
	return nil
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
