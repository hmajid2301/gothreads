package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

type WearSource string

const (
	WearSourceManual   WearSource = "manual"
	WearSourceCalendar WearSource = "calendar"
)

type WearEvent struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	ItemID    uuid.UUID
	WornOn    time.Time
	Source    WearSource
	Notes     string
	CreatedAt time.Time
	WearCount int
	Laundry Laundry
	Price *Money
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
