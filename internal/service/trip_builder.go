package service

import (
	"context"
	"time"

	"github.com/gofrs/uuid/v5"
)

type TripBuilderDay struct {
	Owner, TripID uuid.UUID
	Day           time.Time
}

type TripBuilderSaveInput struct {
	TripPlanEdit
	Day, Today   time.Time
	EditOutfitID uuid.UUID
	Outfit       CreateOutfitInput
}

func (s *TripService) BuilderDraft(ctx context.Context, input TripBuilderDay) (uuid.UUID, error) {
	input.Day = tripDate(input.Day)
	return s.store.GetTripBuilderDraft(ctx, input)
}

func (s *TripService) SaveBuilderDraft(ctx context.Context, input TripBuilderSaveInput) (uuid.UUID, error) {
	input, err := normalizeTripBuilder(input)
	if err != nil {
		return uuid.Nil, err
	}
	return s.store.SaveTripBuilderDraft(ctx, input)
}

func (s *TripService) SaveBuilderLook(ctx context.Context, input TripBuilderSaveInput) (Trip, error) {
	input, err := normalizeTripBuilder(input)
	if err != nil {
		return Trip{}, err
	}
	if len(input.Outfit.ItemIDs) == 0 || input.Today.IsZero() {
		return Trip{}, ErrEmptyTripOutfit
	}
	input.Outfit.Name = TripConfirmName(input.Outfit.Name, "")
	return s.store.PlanTripBuilderLook(ctx, input)
}

func normalizeTripBuilder(input TripBuilderSaveInput) (TripBuilderSaveInput, error) {
	input.Day, input.Today = tripDate(input.Day), tripDate(input.Today)
	var err error
	input.Outfit, err = normalizeDraft(input.Outfit)
	input.Outfit.ItemIDs = nonNilUniqueIDs(input.Outfit.ItemIDs)
	return input, err
}
