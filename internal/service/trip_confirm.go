package service

import (
	"context"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

type TripConfirmPlan struct {
	Date      time.Time
	Title     string
	ItemIDs   []uuid.UUID
	ReuseID   uuid.UUID
	ReuseName string
	Closest   *OutfitMatch
}

type OutfitMatch struct {
	ID            uuid.UUID
	Name          string
	Shared, Total int
}

type ConfirmTripDaysInput struct {
	TripPlanEdit
	Today time.Time
	Days  []ConfirmTripDay
}

type ConfirmTripDay struct {
	Date     time.Time
	Name     string
	OutfitID uuid.UUID
}

func (s *TripService) PreviewConfirm(ctx context.Context, owner, tripID uuid.UUID) ([]TripConfirmPlan, error) {
	return s.store.PreviewTripConfirm(ctx, owner, tripID)
}

func (s *TripService) ConfirmDays(ctx context.Context, input ConfirmTripDaysInput) (Trip, error) {
	if len(input.Days) == 0 || len(input.Days) > 14 || input.Today.IsZero() {
		return Trip{}, ErrInvalidTripDay
	}
	input.Today = tripDate(input.Today)
	days := make([]ConfirmTripDay, len(input.Days))
	seen := make(map[time.Time]bool, len(input.Days))
	for i, day := range input.Days {
		day.Date = tripDate(day.Date)
		if day.Date.IsZero() || seen[day.Date] {
			return Trip{}, ErrInvalidTripDay
		}
		seen[day.Date] = true
		days[i] = day
	}
	input.Days = days
	return s.store.ConfirmTripDays(ctx, input)
}

func TripConfirmName(name, title string) string {
	for _, value := range []string{name, title} {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return "Trip look"
}
