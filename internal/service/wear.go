package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
)

type WearSource string

const (
	WearSourceManual   WearSource = "manual"
	WearSourceCalendar WearSource = "calendar"
)

type WearEvent struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	ItemID     uuid.UUID
	WornOn     time.Time
	Source     WearSource
	OutfitName string
	Occasions  []string
	Notes      string
	CreatedAt  time.Time
	WearCount  int
	Laundry    Laundry
	Price      *Money
	Item       *Item
	Net        *NetCost
	WornWith   []ItemRef
}

type WashEvent struct {
	ID          uuid.UUID
	WashedOn    time.Time
	WearsBefore int
}

type CoWear struct {
	WornOn time.Time
	Item   Item
}

type Laundry struct {
	WearsSinceWash int
	Threshold      int
}

type CreateWearEventInput struct {
	ItemID uuid.UUID
	WornOn time.Time
	Source WearSource
	Notes  string
}

type MarkWashedInput struct {
	ItemID   uuid.UUID
	WashedOn time.Time
}

type DeleteWearEventInput struct {
	ItemID uuid.UUID
	WearID uuid.UUID
}

type WearTotals struct {
	WearCount int
	Laundry   Laundry
	Price     *Money
	Item      *Item
	Net       *NetCost
}

var ErrWearNotFound = errors.New("wear event not found")

type WearStore interface {
	CreateWearEvent(ctx context.Context, input CreateWearEventInput) (WearEvent, error)
	MarkItemWashed(ctx context.Context, input MarkWashedInput) (Laundry, error)
	ListItemWearEvents(ctx context.Context, itemID uuid.UUID) ([]WearEvent, error)
	DeleteWearEvent(ctx context.Context, input DeleteWearEventInput) (WearTotals, error)
	ListItemCoWears(ctx context.Context, itemID uuid.UUID) ([]CoWear, error)
	ListItemWashEvents(ctx context.Context, itemID uuid.UUID) ([]WashEvent, error)
}

type WearItems interface {
	GetItem(ctx context.Context, itemID uuid.UUID) (Item, error)
}

type WearService struct {
	store WearStore
	items WearItems
	now   func() time.Time
}

func NewWearService(store WearStore) *WearService {
	return &WearService{store: store, now: time.Now}
}

func (s *WearService) WithNow(now func() time.Time) *WearService {
	s.now = now
	return s
}

func (s *WearService) WithItems(items WearItems) *WearService {
	s.items = items
	return s
}

func (s *WearService) itemCost(ctx context.Context, itemID uuid.UUID) (*Item, *NetCost) {
	if s.items == nil {
		return nil, nil
	}
	item, err := s.items.GetItem(ctx, itemID)
	if err != nil {
		slog.WarnContext(ctx, "failed to reload item for net cost", slog.Any("error", err), slog.String("item_id", itemID.String()))
		return nil, nil
	}
	net, ok := ItemNetCost(item)
	if !ok {
		return &item, nil
	}
	return &item, &net
}

func (s *WearService) LogWear(ctx context.Context, input CreateWearEventInput) (WearEvent, error) {
	event, err := s.store.CreateWearEvent(ctx, input)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return WearEvent{}, ErrItemNotFound
		}
		return WearEvent{}, fmt.Errorf("failed to log wear: %w", err)
	}

	event.Item, event.Net = s.itemCost(ctx, event.ItemID)
	return event, nil
}

func (s *WearService) MarkWashed(ctx context.Context, itemID uuid.UUID) (Laundry, error) {
	laundry, err := s.store.MarkItemWashed(ctx, MarkWashedInput{ItemID: itemID, WashedOn: clock.TodayAt(s.now(), clock.Location(ctx))})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Laundry{}, ErrItemNotFound
		}
		return Laundry{}, fmt.Errorf("failed to mark item washed: %w", err)
	}

	return laundry, nil
}

func (s *WearService) ListItemWear(ctx context.Context, itemID uuid.UUID) ([]WearEvent, error) {
	events, err := s.store.ListItemWearEvents(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item wear: %w", err)
	}

	return events, nil
}

func (s *WearService) DeleteWear(ctx context.Context, input DeleteWearEventInput) (WearTotals, error) {
	totals, err := s.store.DeleteWearEvent(ctx, input)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return WearTotals{}, ErrWearNotFound
		}
		return WearTotals{}, fmt.Errorf("failed to delete wear: %w", err)
	}

	totals.Item, totals.Net = s.itemCost(ctx, input.ItemID)
	return totals, nil
}
