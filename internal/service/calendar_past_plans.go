package service

import (
	"context"
	"fmt"
	"slices"
	"time"
)

const PastPlansWindowDays = 30

// Kept in one place so a shared "today" resolver can replace the caller's today later.
func IsPastDay(day, today time.Time) bool {
	return day.Before(today)
}

func (d OutfitDay) Unconfirmed(today time.Time) bool {
	return d.Status == OutfitDayPlanned && IsPastDay(d.Day, today)
}

func (s *CalendarService) PastPlans(ctx context.Context, today time.Time) ([]OutfitDay, error) {
	days, err := s.store.ListOutfitDays(ctx, today.AddDate(0, 0, -PastPlansWindowDays), today.AddDate(0, 0, -1))
	if err != nil {
		return nil, fmt.Errorf("failed to list past plans: %w", err)
	}
	plans := make([]OutfitDay, 0, len(days))
	for _, d := range slices.Backward(days) {
		if d.Unconfirmed(today) {
			plans = append(plans, d)
		}
	}
	return plans, nil
}
