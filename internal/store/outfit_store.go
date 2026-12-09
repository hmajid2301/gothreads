package store

import (
	"context"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type OutfitStore struct {
	queries *db.Queries
}

func NewOutfitStore(queries *db.Queries) *OutfitStore {
	return &OutfitStore{queries: queries}
}

func (s *OutfitStore) CreateOutfit(ctx context.Context, params service.CreateOutfitParams) (service.Outfit, error) {
	outfit, err := s.queries.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID:      params.UserID,
		Name:        params.Name,
		Description: firstNonEmptyPtr(params.Description),
		Occasion:    firstNonEmptyPtr(params.Occasion),
	})
	if err != nil {
		return service.Outfit{}, err
	}
	return toOutfit(outfit), nil
}

func (s *OutfitStore) ListOutfits(ctx context.Context, occasion string) ([]service.Outfit, error) {
	outfits, err := s.queries.ListOutfits(ctx, firstNonEmptyPtr(occasion))
	if err != nil {
		return nil, err
	}

	out := make([]service.Outfit, len(outfits))
	for i, o := range outfits {
		out[i] = toOutfit(o)
	}
	return out, nil
}

func (s *OutfitStore) GetOutfit(ctx context.Context, id uuid.UUID) (service.Outfit, error) {
	outfit, err := s.queries.GetOutfit(ctx, id)
	if err != nil {
		return service.Outfit{}, mapNotFound(err)
	}
	return toOutfit(outfit), nil
}

func (s *OutfitStore) DeleteOutfit(ctx context.Context, id uuid.UUID) error {
	return mapNotFound(s.queries.DeleteOutfit(ctx, id))
}

func (s *OutfitStore) AddItemToOutfit(ctx context.Context, params service.AddItemToOutfitParams) error {
	return s.queries.AddItemToOutfit(ctx, db.AddItemToOutfitParams{OutfitID: params.OutfitID, ItemID: params.ItemID})
}

func (s *OutfitStore) GetOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]service.Item, error) {
	items, err := s.queries.GetOutfitItems(ctx, outfitID)
	if err != nil {
		return nil, err
	}
	return toItems(items), nil
}

func (s *OutfitStore) UpdateOutfit(ctx context.Context, params service.UpdateOutfitParams) (service.Outfit, error) {
	row, err := s.queries.UpdateOutfit(ctx, db.UpdateOutfitParams{
		ID:          params.ID,
		Name:        params.Name,
		Description: firstNonEmptyPtr(params.Description),
		Occasion:    firstNonEmptyPtr(params.Occasion),
		ItemIds:     params.ItemIDs,
	})
	if err != nil {
		return service.Outfit{}, mapNotFound(err)
	}
	return toOutfit(db.Outfit(row)), nil
}
