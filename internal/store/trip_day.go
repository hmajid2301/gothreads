package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func tripDBDate(day time.Time) pgtype.Date {
	return pgtype.Date{Time: day, Valid: true}
}

func (s *TripStore) SetTripOutfit(ctx context.Context, input service.SetTripOutfitInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, trip db.Trip) error {
			if !tripIncludesDay(trip, input.Day) {
				return service.ErrInvalidTripDay
			}
			if err := q.LockCalendarDay(ctx, tripDBDate(input.Day)); err != nil {
				return err
			}
			if err := checkTripOutfit(ctx, q, db.GetTripOutfitParams{UserID: input.Owner, OutfitID: input.OutfitID}); err != nil {
				return err
			}
			return writeConfirmedTripDay(ctx, q, confirmedTripDay{tripID: trip.ID, outfitID: input.OutfitID, day: input.Day, today: input.Today})
		},
	})
}

func checkTripOutfit(ctx context.Context, q *db.Queries, params db.GetTripOutfitParams) error {
	outfit, err := q.GetTripOutfit(ctx, params)
	if err != nil {
		return mapNotFound(err)
	}
	if len(outfit.ItemIds) == 0 {
		return service.ErrEmptyTripOutfit
	}
	_, err = lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: params.UserID, ItemIds: outfit.ItemIds})
	return err
}

func (s *TripStore) ClearTripDay(ctx context.Context, input service.ClearTripDayInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, trip db.Trip) error {
			if !tripIncludesDay(trip, input.Day) {
				return service.ErrInvalidTripDay
			}
			date := tripDBDate(input.Day)
			if err := q.LockCalendarDay(ctx, date); err != nil {
				return err
			}
			if err := clearFirstCalendarEntry(ctx, q, date); err != nil {
				return err
			}
			return deleteProposedTripDay(ctx, q, db.DeleteTripLookParams{TripID: trip.ID, LookDate: date})
		},
	})
}

func clearFirstCalendarEntry(ctx context.Context, q *db.Queries, date pgtype.Date) error {
	id, err := q.ResolveCalendarEntry(ctx, db.ResolveCalendarEntryParams{WornOn: date})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return q.ClearOutfitDay(ctx, id)
}

func (s *TripStore) MoveTripLook(ctx context.Context, input service.MoveTripLookInput) (service.Trip, error) {
	return s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, trip db.Trip) error {
			if !tripIncludesDay(trip, input.From) || !tripIncludesDay(trip, input.To) || input.From.Equal(input.To) {
				return service.ErrInvalidTripDay
			}
			return moveTripDays(ctx, q, input)
		},
	})
}

func moveTripDays(ctx context.Context, q *db.Queries, input service.MoveTripLookInput) error {
	first, last := input.From, input.To
	if first.After(last) {
		first, last = last, first
	}
	for _, date := range []time.Time{first, last} {
		if err := q.LockCalendarDay(ctx, tripDBDate(date)); err != nil {
			return err
		}
	}
	calendarDays, err := q.ListCalendarDaysInRange(ctx, db.ListCalendarDaysInRangeParams{
		FromDay: tripDBDate(first), ToDay: tripDBDate(last),
	})
	if err != nil {
		return err
	}
	proposals, err := q.ListTripDays(ctx, db.ListTripDaysParams{UserID: input.Owner, TripIds: []uuid.UUID{input.TripID}})
	if err != nil {
		return err
	}
	type dayPlan struct {
		title    string
		outfitID uuid.UUID
		ids      []uuid.UUID
		details  db.GetTripDayMoveDetailsRow
	}
	dates := []time.Time{input.From, input.To}
	plans := make([]dayPlan, len(dates))
	for _, date := range dates {
		count := 0
		for _, day := range calendarDays {
			if day.WornOn.Time.Equal(date) {
				count++
			}
		}
		if count > 1 {
			return service.ErrTripDayConfirmed
		}
	}
	var ids []uuid.UUID
	for i, date := range dates {
		if pos := slices.IndexFunc(calendarDays, func(day db.ListCalendarDaysInRangeRow) bool { return day.WornOn.Time.Equal(date) }); pos >= 0 {
			day := calendarDays[pos]
			details, err := q.GetTripDayMoveDetails(ctx, db.GetTripDayMoveDetailsParams{UserID: input.Owner, WornOn: tripDBDate(date)})
			if err != nil {
				return err
			}
			plans[i] = dayPlan{outfitID: day.OutfitID, ids: day.ItemIds, details: details}
		} else if pos := slices.IndexFunc(proposals, func(day db.ListTripDaysRow) bool { return day.LookDate.Time.Equal(date) }); pos >= 0 {
			day := proposals[pos]
			plans[i] = dayPlan{title: day.Title, ids: day.ItemIds}
		}
		ids = append(ids, plans[i].ids...)
		ids = append(ids, plans[i].details.Swaps...)
	}
	if plans[0].outfitID == uuid.Nil && len(plans[0].ids) == 0 {
		return service.ErrNotFound
	}
	if _, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: ids}); err != nil {
		return err
	}
	for i, date := range dates {
		if plans[i].outfitID != uuid.Nil {
			if err := clearFirstCalendarEntry(ctx, q, tripDBDate(date)); err != nil {
				return err
			}
		}
		if err := deleteProposedTripDay(ctx, q, db.DeleteTripLookParams{TripID: input.TripID, LookDate: tripDBDate(date)}); err != nil {
			return err
		}
	}
	for i, date := range dates {
		plan := plans[1-i]
		if plan.outfitID == uuid.Nil {
			if len(plan.ids) != 0 {
				if err := replaceTripLook(ctx, q, db.AddTripLookItemsParams{TripID: input.TripID, LookDate: tripDBDate(date), ItemIds: plan.ids}, plan.title); err != nil {
					return err
				}
			}
			continue
		}
		if err := writeConfirmedTripDay(ctx, q, confirmedTripDay{tripID: input.TripID, outfitID: plan.outfitID, day: date, today: input.Today, label: plan.details.Label}); err != nil {
			return err
		}
		if err := restoreTripDayDetails(ctx, q, movedTripDayDetails{date: tripDBDate(date), details: plan.details}); err != nil {
			return err
		}
	}
	return nil
}

type movedTripDayDetails struct {
	date    pgtype.Date
	details db.GetTripDayMoveDetailsRow
}

func restoreTripDayDetails(ctx context.Context, q *db.Queries, input movedTripDayDetails) error {
	id, err := q.ResolveCalendarEntry(ctx, db.ResolveCalendarEntryParams{WornOn: input.date})
	if err != nil {
		return err
	}
	if len(input.details.Swaps) != 0 {
		if _, err := q.SetOutfitDayItems(ctx, db.SetOutfitDayItemsParams{EntryID: id, ItemIds: input.details.Swaps}); err != nil {
			return err
		}
	}
	if input.details.PhotoUrl != nil {
		if _, err := q.SetOutfitDayPhoto(ctx, db.SetOutfitDayPhotoParams{EntryID: id, PhotoUrl: *input.details.PhotoUrl}); err != nil {
			return err
		}
	}
	if len(input.details.Occasions) != 0 {
		return q.InsertOutfitDayOccasions(ctx, db.InsertOutfitDayOccasionsParams{EntryID: id, OccasionIds: input.details.Occasions})
	}
	return nil
}
