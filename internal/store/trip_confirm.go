package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *TripStore) PreviewTripConfirm(ctx context.Context, owner, tripID uuid.UUID) ([]service.TripConfirmPlan, error) {
	if !tripOwner(ctx, owner) {
		return nil, service.ErrNotFound
	}
	var plans []service.TripConfirmPlan
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		row, err := q.GetTrip(ctx, db.GetTripParams{UserID: owner, ID: tripID})
		if err != nil {
			return mapNotFound(err)
		}
		trips := []service.Trip{toTrip(row)}
		if err := loadTripPlans(ctx, q, owner, trips); err != nil {
			return err
		}
		for _, day := range trips[0].Days {
			if !day.Proposed {
				continue
			}
			plan := service.TripConfirmPlan{Date: day.Date, Title: day.Title, ItemIDs: day.ItemIDs}
			exact, err := q.FindOutfitWithItems(ctx, db.FindOutfitWithItemsParams{UserID: owner, ItemIds: day.ItemIDs})
			if err == nil {
				plan.ReuseID, plan.ReuseName = exact.ID, exact.Name
			} else if errors.Is(err, pgx.ErrNoRows) {
				closest, err := q.ClosestOutfits(ctx, db.ClosestOutfitsParams{UserID: owner, ItemIds: day.ItemIDs})
				if err != nil {
					return err
				}
				if len(closest) != 0 {
					match := closest[0]
					plan.Closest = &service.OutfitMatch{ID: match.ID, Name: match.Name, Shared: int(match.Shared), Total: int(match.Total)}
				}
			} else {
				return err
			}
			plans = append(plans, plan)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to preview trip confirmation: %w", err)
	}
	return plans, nil
}

func (s *TripStore) ConfirmTripDays(ctx context.Context, input service.ConfirmTripDaysInput) (service.Trip, error) {
	var reused []service.Outfit
	updated, err := s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, trip db.Trip) error {
			days := slices.Clone(input.Days)
			slices.SortFunc(days, func(a, b service.ConfirmTripDay) int { return a.Date.Compare(b.Date) })
			looks, err := q.ListTripDays(ctx, db.ListTripDaysParams{UserID: input.Owner, TripIds: []uuid.UUID{input.TripID}})
			if err != nil {
				return err
			}
			for _, day := range days {
				if !tripIncludesDay(trip, day.Date) {
					return service.ErrInvalidTripDay
				}
				if err := rejectConfirmedTripDay(ctx, q, db.TripDayIsConfirmedParams{UserID: input.Owner, WornOn: tripDBDate(day.Date)}); err != nil {
					return err
				}
				i := slices.IndexFunc(looks, func(look db.ListTripDaysRow) bool { return look.LookDate.Time.Equal(day.Date) })
				if i < 0 {
					return service.ErrNotFound
				}
				look := looks[i]
				outfitID := day.OutfitID
				if outfitID != uuid.Nil {
					if err := checkTripOutfit(ctx, q, db.GetTripOutfitParams{UserID: input.Owner, OutfitID: outfitID}); err != nil {
						return err
					}
				} else {
					outfit, err := resolveTripOutfit(ctx, q, proposedOutfit{owner: input.Owner, ids: look.ItemIds, name: service.TripConfirmName(day.Name, look.Title)})
					if err != nil {
						return err
					}
					outfitID = outfit.ID
					if outfit.Reused && !slices.ContainsFunc(reused, func(o service.Outfit) bool { return o.ID == outfit.ID }) {
						reused = append(reused, outfit)
					}
				}
				if err := writeConfirmedTripDay(ctx, q, confirmedTripDay{tripID: trip.ID, outfitID: outfitID, day: day.Date, today: input.Today}); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err == nil {
		updated.ReusedOutfits = reused
	}
	return updated, err
}

type proposedOutfit struct {
	owner uuid.UUID
	ids   []uuid.UUID
	name  string
}

func resolveTripOutfit(ctx context.Context, q *db.Queries, input proposedOutfit) (service.Outfit, error) {
	exact, err := q.FindOutfitWithItems(ctx, db.FindOutfitWithItemsParams{UserID: input.owner, ItemIds: input.ids})
	if err == nil {
		return service.Outfit{ID: exact.ID, Name: exact.Name, Reused: true}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return service.Outfit{}, err
	}
	outfit, err := q.CreateOutfit(ctx, db.CreateOutfitParams{UserID: input.owner, Name: input.name, ItemIds: input.ids, Seasons: []string{}})
	return service.Outfit{ID: outfit.ID}, err
}

type confirmedTripDay struct {
	tripID, outfitID uuid.UUID
	day, today       time.Time
	label            *string
}

func writeConfirmedTripDay(ctx context.Context, q *db.Queries, input confirmedTripDay) error {
	_, err := setCalendarOutfit(ctx, q, service.SetOutfitDayParams{
		Day: input.day, OutfitID: input.outfitID, Status: service.OutfitDayStatusForDate(input.day, input.today), Label: input.label,
	})
	if err != nil {
		return mapNotFound(err)
	}
	return deleteProposedTripDay(ctx, q, db.DeleteTripLookParams{TripID: input.tripID, LookDate: pgtype.Date{Time: input.day, Valid: true}})
}

func deleteProposedTripDay(ctx context.Context, q *db.Queries, params db.DeleteTripLookParams) error {
	if err := q.DeleteTripLook(ctx, params); err != nil {
		return err
	}
	if err := q.DeleteTripDayDraftOutfit(ctx, db.DeleteTripDayDraftOutfitParams{TripID: params.TripID, Day: params.LookDate}); err != nil {
		return err
	}
	return q.DeleteTripDayDraft(ctx, db.DeleteTripDayDraftParams{TripID: params.TripID, Day: params.LookDate})
}
