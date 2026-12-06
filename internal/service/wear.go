package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

// WearSource records how a wear event was logged.
type WearSource string

const (
	WearSourceManual   WearSource = "manual"
	WearSourceCalendar WearSource = "calendar"
)

// WearEvent is one append-only, item-level wear record. Wear history is the
// source of truth; Item.WearCount is a cached derivative of it.
type WearEvent struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	ItemID    uuid.UUID
	WornOn    time.Time
	Source    WearSource
	Notes     string
	CreatedAt time.Time
}

type CreateWearEventInput struct {
	ItemID uuid.UUID
	WornOn time.Time
	Source WearSource
	Notes  string
}

var ErrInvalidWear = errors.New("invalid wear event")

// futureSlack tolerates "today" in timezones ahead of the server.
const futureSlack = 24 * time.Hour

type WearStore interface {
	CreateWearEvent(ctx context.Context, input CreateWearEventInput) (WearEvent, error)
}

type WearService struct {
	store WearStore
}

func NewWearService(store WearStore) *WearService {
	return &WearService{store: store}
}

// LogWear appends one item-level wear event. WornOn's calendar day (in its own
// location) is what gets stored, so callers should pass the user's local date.
func (s *WearService) LogWear(ctx context.Context, input CreateWearEventInput) (WearEvent, error) {
	if err := validateWear(input); err != nil {
		return WearEvent{}, err
	}

	event, err := s.store.CreateWearEvent(ctx, input)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return WearEvent{}, ErrItemNotFound
		}
		return WearEvent{}, fmt.Errorf("failed to log wear: %w", err)
	}

	return event, nil
}

func validateWear(input CreateWearEventInput) error {
	switch {
	case input.ItemID == uuid.Nil:
		return fmt.Errorf("%w: missing item", ErrInvalidWear)
	case input.Source != WearSourceManual && input.Source != WearSourceCalendar:
		return fmt.Errorf("%w: unknown source %q", ErrInvalidWear, input.Source)
	case input.WornOn.IsZero():
		return fmt.Errorf("%w: missing date", ErrInvalidWear)
	case input.WornOn.After(time.Now().Add(futureSlack)):
		return fmt.Errorf("%w: date in the future", ErrInvalidWear)
	}
	return nil
}
