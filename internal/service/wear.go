package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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

type Purchase struct {
	On       time.Time
	Bought   bool
	Price    *Money
	Retailer string
}

type ItemHistory struct {
	Wears         []WearEvent
	Washes        []WashEvent
	Repairs       []Repair
	Purchase      Purchase
	OftenWornWith []ItemCount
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

var (
	ErrWearNotFound          = errors.New("wear event not found")
	ErrWearDependencyMissing = errors.New("wear service dependency not set")
)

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

type WearRepairs interface {
	ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]Repair, error)
}

type WearService struct {
	store        WearStore
	items        WearItems
	repairs      WearRepairs
	achievements AchievementsSweepEnqueuer
	now          func() time.Time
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

func (s *WearService) WithRepairs(repairs WearRepairs) *WearService {
	s.repairs = repairs
	return s
}

func (s *WearService) WithAchievements(enq AchievementsSweepEnqueuer) *WearService {
	s.achievements = enq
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

	requestAchievementsSweep(ctx, s.achievements)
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

	requestAchievementsSweep(ctx, s.achievements)
	totals.Item, totals.Net = s.itemCost(ctx, input.ItemID)
	return totals, nil
}

const oftenWornWithLimit = 5

func (s *WearService) ItemHistory(ctx context.Context, itemID uuid.UUID) (ItemHistory, error) {
	if s.items == nil || s.repairs == nil {
		return ItemHistory{}, fmt.Errorf("failed to load item history: %w", ErrWearDependencyMissing)
	}
	item, err := s.items.GetItem(ctx, itemID)
	if err != nil {
		return ItemHistory{}, fmt.Errorf("failed to get item for history: %w", err)
	}
	wears, err := s.store.ListItemWearEvents(ctx, itemID)
	if err != nil {
		return ItemHistory{}, fmt.Errorf("failed to list item wear: %w", err)
	}
	coWears, err := s.store.ListItemCoWears(ctx, itemID)
	if err != nil {
		return ItemHistory{}, fmt.Errorf("failed to list item co-wears: %w", err)
	}
	washes, err := s.store.ListItemWashEvents(ctx, itemID)
	if err != nil {
		return ItemHistory{}, fmt.Errorf("failed to list item washes: %w", err)
	}
	repairs, err := s.repairs.ListItemRepairs(ctx, itemID)
	if err != nil {
		return ItemHistory{}, fmt.Errorf("failed to list item repairs: %w", err)
	}

	byDay, often := wornWith(item, coWears)
	for i := range wears {
		wears[i].WornWith = byDay[wears[i].WornOn.Format(time.DateOnly)]
	}
	return ItemHistory{
		Wears:         wears,
		Washes:        washes,
		Repairs:       repairs,
		Purchase:      purchaseOf(ctx, item),
		OftenWornWith: often,
	}, nil
}

func purchaseOf(ctx context.Context, item Item) Purchase {
	p := Purchase{Price: item.Price, Retailer: item.Retailer}
	if item.AcquiredOn != nil {
		p.On, p.Bought = *item.AcquiredOn, true
		return p
	}
	p.On = clock.TodayAt(item.CreatedAt, clock.Location(ctx))
	return p
}

func copyKey(item Item) uuid.UUID {
	if item.GroupID != nil {
		return *item.GroupID
	}
	return item.ID
}

// Copies of the item are skipped and copies of another item count as that one item.
func wornWith(item Item, coWears []CoWear) (map[string][]ItemRef, []ItemCount) {
	own := copyKey(item)
	byDay := map[string][]ItemRef{}
	seen := map[string]map[uuid.UUID]bool{}
	counts := map[uuid.UUID]*ItemCount{}
	var order []uuid.UUID
	for _, co := range coWears {
		key := copyKey(co.Item)
		day := co.WornOn.Format(time.DateOnly)
		if key == own || seen[day][key] {
			continue
		}
		if seen[day] == nil {
			seen[day] = map[uuid.UUID]bool{}
		}
		seen[day][key] = true
		byDay[day] = append(byDay[day], ItemRef{ID: co.Item.ID, Name: co.Item.Name, Category: co.Item.Category, ImageURL: co.Item.ImageURL})
		c, ok := counts[key]
		if !ok {
			c = &ItemCount{Item: co.Item, LastWorn: co.WornOn}
			counts[key] = c
			order = append(order, key)
		}
		c.Wears++
		if co.WornOn.After(c.LastWorn) {
			c.LastWorn = co.WornOn
		}
	}

	often := make([]ItemCount, 0, len(order))
	for _, key := range order {
		often = append(often, *counts[key])
	}
	slices.SortStableFunc(often, func(a, b ItemCount) int {
		return cmp.Or(cmp.Compare(b.Wears, a.Wears), b.LastWorn.Compare(a.LastWorn), cmp.Compare(strings.ToLower(a.Item.Name), strings.ToLower(b.Item.Name)))
	})
	if len(often) > oftenWornWithLimit {
		often = often[:oftenWornWithLimit]
	}
	if len(often) == 0 {
		return byDay, nil
	}
	return byDay, often
}
