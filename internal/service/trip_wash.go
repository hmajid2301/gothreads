package service

import (
	"context"
	"time"

	"github.com/gofrs/uuid/v5"
)

const TripWashPromptDays = 14

type TripWashPrompt struct {
	TripID      uuid.UUID
	Destination string
	ItemIDs     []uuid.UUID
}

type TripWashPromptQuery struct {
	Owner        uuid.UUID
	Today, Since time.Time
}

type TripSpan struct {
	ID             uuid.UUID
	Destination    string
	Depart, Return time.Time
}

type TripSpansQuery struct {
	Owner    uuid.UUID
	From, To time.Time
}

type TripPieceFlag struct {
	TripID, ItemID uuid.UUID
	Packed, Worn   bool
}

type TripPieceFlagsQuery struct {
	Owner   uuid.UUID
	TripIDs []uuid.UUID
}

type TripWashStore interface {
	TripWashPrompt(context.Context, TripWashPromptQuery) (*TripWashPrompt, error)
	DismissTripWashPrompt(ctx context.Context, owner, tripID uuid.UUID) error
	TripSpans(context.Context, TripSpansQuery) ([]TripSpan, error)
	TripPieceFlags(context.Context, TripPieceFlagsQuery) ([]TripPieceFlag, error)
}

func (s *TripService) WithWash(store TripWashStore) *TripService {
	s.wash = store
	return s
}

func (s *TripService) WashPrompt(ctx context.Context, owner uuid.UUID, today time.Time) (*TripWashPrompt, error) {
	if s.wash == nil {
		return nil, nil
	}
	today = tripDate(today)
	return s.wash.TripWashPrompt(ctx, TripWashPromptQuery{Owner: owner, Today: today, Since: today.AddDate(0, 0, -TripWashPromptDays)})
}

func (s *TripService) DismissWashPrompt(ctx context.Context, owner, tripID uuid.UUID) error {
	if s.wash == nil {
		return nil
	}
	return s.wash.DismissTripWashPrompt(ctx, owner, tripID)
}

func (s *TripService) Spans(ctx context.Context, owner uuid.UUID, from, to time.Time) ([]TripSpan, error) {
	if s.wash == nil {
		return nil, nil
	}
	return s.wash.TripSpans(ctx, TripSpansQuery{Owner: owner, From: tripDate(from), To: tripDate(to)})
}

func (s *TripService) PieceFlags(ctx context.Context, owner uuid.UUID, tripIDs []uuid.UUID) ([]TripPieceFlag, error) {
	if s.wash == nil || len(tripIDs) == 0 {
		return nil, nil
	}
	return s.wash.TripPieceFlags(ctx, TripPieceFlagsQuery{Owner: owner, TripIDs: tripIDs})
}
