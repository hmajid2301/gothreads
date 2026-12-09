package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrFutureDay         = errors.New("day is in the future")
	ErrOutfitDayNotFound = errors.New("no planned outfit for day")
)

// OutfitDayStatus says whether a day's outfit was worn or is only planned.
type OutfitDayStatus string

const (
	OutfitDayPlanned OutfitDayStatus = "planned"
	OutfitDayWorn    OutfitDayStatus = "worn"
)

// OutfitDay is the outfit worn, or planned, on one calendar day.
type OutfitDay struct {
	Day        time.Time
	OutfitID   uuid.UUID
	OutfitName string
	Status     OutfitDayStatus
}

type SetOutfitDayParams struct {
	Day      time.Time
	OutfitID uuid.UUID
	Status   OutfitDayStatus
}

type CalendarStore interface {
	ListOutfitDays(ctx context.Context, from, to time.Time) ([]OutfitDay, error)
	SetOutfitDay(ctx context.Context, params SetOutfitDayParams) (OutfitDay, error)
	ConfirmOutfitDay(ctx context.Context, day time.Time) (OutfitDay, error)
	ClearOutfitDay(ctx context.Context, day time.Time) error
}

type CalendarService struct {
	store CalendarStore
}

func NewCalendarService(store CalendarStore) *CalendarService {
	return &CalendarService{store: store}
}

// ListMonth returns the outfit days in the month containing month.
func (s *CalendarService) ListMonth(ctx context.Context, month time.Time) ([]OutfitDay, error) {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	days, err := s.store.ListOutfitDays(ctx, first, first.AddDate(0, 1, -1))
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit days: %w", err)
	}
	return days, nil
}

// GetDay returns the outfit worn on day, or nil if none.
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

// SetOutfitDay assigns an outfit to a day. today is the user's local date:
// days after it are planned and log no wear; today and earlier are worn and
// log a calendar wear for each of the outfit's items.
func (s *CalendarService) SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (OutfitDay, error) {
	status := OutfitDayWorn
	if day.After(today) {
		status = OutfitDayPlanned
	}
	od, err := s.store.SetOutfitDay(ctx, SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: status})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return OutfitDay{}, ErrOutfitNotFound
		}
		return OutfitDay{}, fmt.Errorf("failed to set outfit day: %w", err)
	}
	return od, nil
}

// ConfirmOutfitDay marks a planned day as worn ("Wore it") and logs a calendar
// wear for each of its items, exactly once. today is the user's local date;
// a day after it can't have been worn yet.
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

// ClearOutfitDay removes the day's outfit. Logged wears stay (append-only history).
func (s *CalendarService) ClearOutfitDay(ctx context.Context, day time.Time) error {
	if err := s.store.ClearOutfitDay(ctx, day); err != nil {
		return fmt.Errorf("failed to clear outfit day: %w", err)
	}
	return nil
}
