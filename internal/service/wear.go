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
	// Laundry is the item's laundry state after this event.
	Laundry Laundry
}

// Laundry tracks wears since an item was last washed against the owner's
// threshold. WearCount stays the lifetime total; this resets on wash.
type Laundry struct {
	WearsSinceWash int
	Threshold      int
}

// NeedsWash reports whether the item has hit its wear limit.
func (l Laundry) NeedsWash() bool {
	return l.Threshold > 0 && l.WearsSinceWash >= l.Threshold
}

type CreateWearEventInput struct {
	ItemID uuid.UUID
	WornOn time.Time
	Source WearSource
	Notes  string
}

type WearStore interface {
	CreateWearEvent(ctx context.Context, input CreateWearEventInput) (WearEvent, error)
	MarkItemWashed(ctx context.Context, itemID uuid.UUID) (Laundry, error)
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

// MarkWashed resets an item's wears-since-wash counter.
func (s *WearService) MarkWashed(ctx context.Context, itemID uuid.UUID) (Laundry, error) {
	laundry, err := s.store.MarkItemWashed(ctx, itemID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Laundry{}, ErrItemNotFound
		}
		return Laundry{}, fmt.Errorf("failed to mark item washed: %w", err)
	}

	return laundry, nil
}
