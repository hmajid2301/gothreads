package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

type TripLaundryInput struct {
	Trip          Trip
	Today         time.Time
	PlannedBefore map[uuid.UUID]int
}

type TripLaundry struct {
	WashFirst []TripWashFirst
	OverLimit []TripOverLimit
}

type TripWashFirst struct {
	Item  Item
	Wears int
}

type TripOverLimit struct {
	Item         Item
	Day          time.Time
	Wears, Limit int
}

func BuildTripLaundry(in TripLaundryInput) TripLaundry {
	days := slices.Clone(in.Trip.Days)
	slices.SortFunc(days, func(a, b TripDay) int { return a.Date.Compare(b.Date) })
	started := !in.Today.Before(in.Trip.Settings.Depart)
	var laundry TripLaundry
	for _, piece := range in.Trip.Pieces {
		item := piece.Item
		if piece.LaundryIgnored || item.Laundry.Threshold <= NeverWashThreshold || !tripUsesItem(days, item.ID) {
			continue
		}
		count := item.Laundry.WearsSinceWash
		if !started {
			count += in.PlannedBefore[item.ID]
			if count >= item.Laundry.Threshold {
				laundry.WashFirst = append(laundry.WashFirst, TripWashFirst{Item: item, Wears: count})
				count = 0
			}
		}
		for _, day := range days {
			if !day.Date.After(in.Today) || !slices.Contains(day.ItemIDs, item.ID) {
				continue
			}
			count++
			if count > item.Laundry.Threshold {
				laundry.OverLimit = append(laundry.OverLimit, TripOverLimit{Item: item, Day: day.Date, Wears: count, Limit: item.Laundry.Threshold})
				break
			}
		}
	}
	slices.SortStableFunc(laundry.OverLimit, func(a, b TripOverLimit) int { return a.Day.Compare(b.Day) })
	return laundry
}

func tripLaundryCandidates(trip Trip) bool {
	return slices.ContainsFunc(trip.Pieces, func(piece TripPiece) bool {
		return !piece.LaundryIgnored && piece.Item.Laundry.Threshold > NeverWashThreshold && tripUsesItem(trip.Days, piece.Item.ID)
	})
}

func tripUsesItem(days []TripDay, id uuid.UUID) bool {
	return slices.ContainsFunc(days, func(day TripDay) bool { return slices.Contains(day.ItemIDs, id) })
}

type TripLaundryQuery struct {
	Owner uuid.UUID
	Trip  Trip
	Today time.Time
}

type PlannedWearsInput struct {
	Owner    uuid.UUID
	From, To time.Time
}

type TripIgnoreLaundryInput struct {
	TripPlanEdit
	ItemID uuid.UUID
}

func (s *TripService) Laundry(ctx context.Context, query TripLaundryQuery) (TripLaundry, error) {
	today := tripDate(query.Today)
	from, to := today.AddDate(0, 0, 1), query.Trip.Settings.Depart.AddDate(0, 0, -1)
	var planned map[uuid.UUID]int
	if !from.After(to) && tripLaundryCandidates(query.Trip) {
		var err error
		planned, err = s.store.CountPlannedWears(ctx, PlannedWearsInput{Owner: query.Owner, From: from, To: to})
		if err != nil {
			return TripLaundry{}, fmt.Errorf("failed to count planned wears before the trip: %w", err)
		}
	}
	return BuildTripLaundry(TripLaundryInput{Trip: query.Trip, Today: today, PlannedBefore: planned}), nil
}

func (s *TripService) IgnoreLaundry(ctx context.Context, input TripIgnoreLaundryInput) (Trip, error) {
	return s.store.IgnoreTripLaundry(ctx, input)
}
