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
	// WearCount is the item's cached wear count after this event.
	WearCount int
}

type CreateWearEventInput struct {
	ItemID uuid.UUID
	WornOn time.Time
	Source WearSource
	Notes  string
}

type WearStore interface {
	CreateWearEvent(ctx context.Context, input CreateWearEventInput) (WearEvent, error)
}

type WearService struct {
	store WearStore
}

func NewWearService(store WearStore) *WearService {
	return &WearService{store: store}
}

// LogWear appends one item-level wear event. The handler validates input (VAL-1).
// WornOn's calendar day is what gets stored, so pass the user's local date.
func (s *WearService) LogWear(ctx context.Context, input CreateWearEventInput) (WearEvent, error) {
	event, err := s.store.CreateWearEvent(ctx, input)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return WearEvent{}, ErrItemNotFound
		}
		return WearEvent{}, fmt.Errorf("failed to log wear: %w", err)
	}

	return event, nil
}
