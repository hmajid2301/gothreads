package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *TripStore) GetTripBuilderDraft(ctx context.Context, input service.TripBuilderDay) (uuid.UUID, error) {
	if !tripOwner(ctx, input.Owner) {
		return uuid.Nil, service.ErrNotFound
	}
	id, err := s.queries.GetTripDayDraft(ctx, db.GetTripDayDraftParams{UserID: input.Owner, TripID: input.TripID, Day: tripDBDate(input.Day)})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to get trip day draft: %w", err)
	}
	return id, nil
}

func (s *TripStore) SaveTripBuilderDraft(ctx context.Context, input service.TripBuilderSaveInput) (uuid.UUID, error) {
	var id uuid.UUID
	_, err := s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID,
		apply: func(q *db.Queries, trip db.Trip) error {
			if !tripIncludesDay(trip, input.Day) {
				return service.ErrInvalidTripDay
			}
			day := tripDBDate(input.Day)
			if err := rejectConfirmedTripDay(ctx, q, db.TripDayIsConfirmedParams{UserID: input.Owner, WornOn: day}); err != nil {
				return err
			}
			if _, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: input.Outfit.ItemIDs}); err != nil {
				return err
			}
			current, err := q.GetTripDayDraft(ctx, db.GetTripDayDraftParams{UserID: input.Owner, TripID: trip.ID, Day: day})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if current != uuid.Nil {
				_, err := q.UpdateOutfit(ctx, builderOutfitParams(builderOutfitUpdate{id: current, outfit: input.Outfit, mode: builderDraftOnly}))
				if err == nil {
					id = current
					return nil
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			id, err = createBuilderOutfit(ctx, q, builderOutfit{owner: input.Owner, outfit: input.Outfit, draft: true})
			if err != nil {
				return err
			}
			return q.UpsertTripDayDraft(ctx, db.UpsertTripDayDraftParams{TripID: trip.ID, Day: day, OutfitID: id})
		},
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (s *TripStore) PlanTripBuilderLook(ctx context.Context, input service.TripBuilderSaveInput) (service.Trip, error) {
	var reused []service.Outfit
	updated, err := s.mutateTrip(ctx, tripMutation{
		owner: input.Owner, id: input.TripID, version: &input.ExpectedVersion,
		apply: func(q *db.Queries, trip db.Trip) error {
			if !tripIncludesDay(trip, input.Day) {
				return service.ErrInvalidTripDay
			}
			day := tripDBDate(input.Day)
			if err := q.LockCalendarDay(ctx, day); err != nil {
				return err
			}
			if _, err := lockTripWardrobe(ctx, q, db.LockTripWardrobeItemsParams{UserID: input.Owner, ItemIds: input.Outfit.ItemIDs}); err != nil {
				return err
			}
			confirmed, err := q.GetCalendarDayOutfit(ctx, db.GetCalendarDayOutfitParams{UserID: input.Owner, WornOn: day})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if confirmed != input.EditOutfitID {
				return service.ErrTripConflict
			}
			draft, err := q.GetTripDayDraft(ctx, db.GetTripDayDraftParams{UserID: input.Owner, TripID: trip.ID, Day: day})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			outfit, err := planBuilderOutfit(ctx, q, builderPlan{input: input, draft: draft})
			if err != nil {
				return err
			}
			if outfit.Reused {
				reused = append(reused, outfit)
			}
			if draft != outfit.ID {
				if err := q.DeleteTripDayDraftOutfit(ctx, db.DeleteTripDayDraftOutfitParams{TripID: trip.ID, Day: day}); err != nil {
					return err
				}
			}
			return writeConfirmedTripDay(ctx, q, confirmedTripDay{tripID: trip.ID, outfitID: outfit.ID, day: input.Day, today: input.Today})
		},
	})
	if err == nil {
		updated.ReusedOutfits = reused
	}
	return updated, err
}

type builderPlan struct {
	input service.TripBuilderSaveInput
	draft uuid.UUID
}

func planBuilderOutfit(ctx context.Context, q *db.Queries, plan builderPlan) (service.Outfit, error) {
	input := plan.input
	if input.EditOutfitID != uuid.Nil {
		_, err := withWornDaysSynced(ctx, q, wornDaysChange{outfitID: input.EditOutfitID, itemIDs: input.Outfit.ItemIDs, apply: func() error {
			_, err := q.UpdateOutfit(ctx, builderOutfitParams(builderOutfitUpdate{id: input.EditOutfitID, outfit: input.Outfit, mode: builderEdit}))
			return err
		}})
		return service.Outfit{ID: input.EditOutfitID}, mapNotFound(err)
	}
	exact, err := q.FindOutfitWithItems(ctx, db.FindOutfitWithItemsParams{UserID: input.Owner, ItemIds: input.Outfit.ItemIDs})
	if err == nil {
		return service.Outfit{ID: exact.ID, Name: exact.Name, Reused: true}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return service.Outfit{}, err
	}
	if plan.draft != uuid.Nil {
		_, err := q.UpdateOutfit(ctx, builderOutfitParams(builderOutfitUpdate{id: plan.draft, outfit: input.Outfit, mode: builderPublish}))
		if err == nil {
			return service.Outfit{ID: plan.draft}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return service.Outfit{}, err
		}
	}
	id, err := createBuilderOutfit(ctx, q, builderOutfit{owner: input.Owner, outfit: input.Outfit})
	return service.Outfit{ID: id}, err
}

type builderOutfit struct {
	owner  uuid.UUID
	outfit service.CreateOutfitInput
	draft  bool
}

func createBuilderOutfit(ctx context.Context, q *db.Queries, input builderOutfit) (uuid.UUID, error) {
	row, err := q.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID: input.owner, Name: input.outfit.Name, Description: optionalString(input.outfit.Description),
		Seasons: service.NormalizeSeasons(input.outfit.Seasons), IsDraft: input.draft,
		Tags: nonNilStrings(input.outfit.Tags), ItemIds: nonNilIDs(input.outfit.ItemIDs),
	})
	return row.ID, err
}

type builderUpdate int

const (
	builderEdit builderUpdate = iota
	builderDraftOnly
	builderPublish
)

type builderOutfitUpdate struct {
	id     uuid.UUID
	outfit service.CreateOutfitInput
	mode   builderUpdate
}

func builderOutfitParams(input builderOutfitUpdate) db.UpdateOutfitParams {
	id, outfit, mode := input.id, input.outfit, input.mode
	positions := make([]int32, len(outfit.ItemIDs))
	for i := range positions {
		positions[i] = int32(i)
	}
	return db.UpdateOutfitParams{
		ID: id, Name: outfit.Name, Description: optionalString(outfit.Description),
		Seasons: service.NormalizeSeasons(outfit.Seasons), Tags: nonNilStrings(outfit.Tags),
		ItemIds: nonNilIDs(outfit.ItemIDs), Positions: positions,
		OnlyDraft: mode != builderEdit, Publish: mode == builderPublish,
	}
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilIDs(in []uuid.UUID) []uuid.UUID {
	if in == nil {
		return []uuid.UUID{}
	}
	return in
}
