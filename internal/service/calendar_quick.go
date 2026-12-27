package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

var ErrAlreadyWorn = errors.New("outfit already worn on day")

type WearTodayInput struct {
	Day      time.Time
	OutfitID uuid.UUID
	Key      uuid.UUID
}

type WearTodayResult struct {
	Entry OutfitDay
}

func (s *CalendarService) WearToday(ctx context.Context, in WearTodayInput) (WearTodayResult, error) {
	entries, err := s.GetEntries(ctx, in.Day)
	if err != nil {
		return WearTodayResult{}, err
	}
	for _, entry := range entries {
		if entry.OutfitID != in.OutfitID {
			continue
		}
		if entry.Status == OutfitDayWorn {
			return WearTodayResult{Entry: entry}, ErrAlreadyWorn
		}
		od, err := s.ConfirmEntry(ctx, ConfirmEntryInput{Ref: EntryRef{Day: in.Day, ID: entry.ID}, Today: in.Day, IdempotencyKey: in.Key})
		if err != nil {
			return WearTodayResult{}, fmt.Errorf("failed to confirm planned outfit: %w", err)
		}
		return WearTodayResult{Entry: od}, nil
	}
	od, err := s.SetEntry(ctx, CalendarSetEntryInput{Ref: EntryRef{Day: in.Day}, Today: in.Day, OutfitID: in.OutfitID, Append: true, IdempotencyKey: in.Key})
	if err != nil {
		return WearTodayResult{}, err
	}
	return WearTodayResult{Entry: od}, nil
}

type QuickAgainInput struct {
	Days    []OutfitDay
	Exclude []uuid.UUID
	Limit   int
}

func QuickAgain(in QuickAgainInput) []OutfitDay {
	days := slices.Clone(in.Days)
	slices.SortStableFunc(days, func(a, b OutfitDay) int { return b.Day.Compare(a.Day) })
	seen := make(map[uuid.UUID]bool, len(in.Exclude))
	for _, id := range in.Exclude {
		seen[id] = true
	}
	var out []OutfitDay
	for _, d := range days {
		if len(out) == in.Limit {
			break
		}
		if d.Status != OutfitDayWorn || seen[d.OutfitID] {
			continue
		}
		seen[d.OutfitID] = true
		out = append(out, d)
	}
	return out
}
