package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service/ai"
)

var outfitRateDisclosure = AIDisclosure{
	Sends: []string{
		"Selected item details, including colour, formality and fabric information where known.",
		fmt.Sprintf("Up to %d photos total, from this outfit and the selected items’ covers.", maxRatingPhotos),
	},
	NotSent:   []string{"Fit photos, calendar photos and body measurements."},
	MaxPhotos: maxRatingPhotos,
}

const maxNamingCovers = 3

var outfitNameDisclosure = AIDisclosure{
	Sends: []string{
		"Selected item details and the current outfit name, if any.",
		fmt.Sprintf("One outfit photo if available, or up to %d garment covers.", maxNamingCovers),
	},
	NotSent:   []string{"Fit photos, calendar photos and body measurements."},
	MaxPhotos: maxNamingCovers,
}

func (s *OutfitService) rateStoredSelection(ctx context.Context, req RateOutfitRequest, payload []byte) (OutfitRatingResult, error) {
	if req.OutfitID == uuid.Nil {
		rating, err := s.RateOutfit(ctx, req.ItemIDs)
		return newOutfitRatingResult(rating), err
	}
	if err := s.checkRatingOutfitOwner(ctx, req.UserID, req.OutfitID); err != nil {
		return OutfitRatingResult{}, err
	}
	var state jobpayloads.OutfitRateState
	if err := json.Unmarshal(payload, &state); err != nil {
		return OutfitRatingResult{}, fmt.Errorf("failed to decode rating selection: %w", err)
	}
	items, err := s.selectedRatingItems(ctx, state.ItemIDs)
	if err != nil {
		return OutfitRatingResult{}, err
	}
	photos, err := s.ListOutfitPhotos(ctx, req.OutfitID)
	if err != nil {
		return OutfitRatingResult{}, err
	}
	var in ai.RateOutfitInput
	batch := aiPhotoBatch{limit: maxRatingPhotos}
	for i, item := range items {
		in.Items = append(in.Items, ai.ItemSummary{ID: item.ID.String(), Name: item.Name, Category: item.Category, Color: item.Color})
		if batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(item, req.UserID), Label: fmt.Sprintf("#%d cover: %s", i+1, item.Name)}) {
			batch.photos[len(batch.photos)-1].ItemRef = i + 1
		}
	}
	outfitPrefix := fmt.Sprintf("outfit-photos/%s/", req.OutfitID)
	for i, photo := range photos {
		batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: aiPhotoKey(photo.ImageURL, outfitPrefix), Label: fmt.Sprintf("Outfit photo %d", i+1)})
	}
	in.Photos = batch.photos
	result, err := s.rater.RateOutfit(ctx, in)
	if err != nil && len(in.Photos) > 0 && ctx.Err() == nil && !aiJobCancelled(ctx, err) {
		s.logger.WarnContext(ctx, "vision outfit rating failed, retrying from item details", "error", err)
		in.Photos = nil
		result, err = s.rater.RateOutfit(ctx, in)
	}
	if err != nil {
		return OutfitRatingResult{}, fmt.Errorf("failed to rate outfit: %w", err)
	}
	rating := newOutfitRatingResult(result)
	rating.V = outfitRatingVersion
	rating.ItemIDs = state.ItemIDs
	rating.PhotoCount = len(in.Photos)
	if rating.PhotoCount > 0 {
		rating.Harmony = photoHarmony(result.Harmony, items)
	}
	if rating.Harmony == nil {
		rating.Harmony = rulesHarmony(items, s.ColourHarmonies(ctx))
	}
	return rating, nil
}

func (s *OutfitService) checkRatingOutfitOwner(ctx context.Context, userID, outfitID uuid.UUID) error {
	outfit, err := s.queries.GetOutfit(ctx, outfitID)
	if isRowNotFound(err) || (err == nil && outfit.UserID != userID) {
		return ErrOutfitNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to get outfit for rating: %w", err)
	}
	return nil
}

func (s *OutfitService) selectedRatingItems(ctx context.Context, ids []uuid.UUID) ([]Item, error) {
	if len(ids) == 0 {
		return nil, ErrNoItemsSelected
	}
	items, err := s.itemLister.ListItemsByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list items for rating: %w", err)
	}
	if len(items) != len(ids) {
		return nil, ErrItemNotFound
	}
	return items, nil
}

type namingPhotoSelection struct {
	Owner, OutfitID uuid.UUID
	Items           []Item
}

func (s *OutfitService) namingPhotos(ctx context.Context, in namingPhotoSelection) []ai.RatingPhoto {
	if s.photos == nil || in.Owner == uuid.Nil {
		return nil
	}
	var batch aiPhotoBatch
	if in.OutfitID != uuid.Nil {
		photos, err := s.ListOutfitPhotos(ctx, in.OutfitID)
		if err == nil {
			prefix := fmt.Sprintf("outfit-photos/%s/", in.OutfitID)
			for _, photo := range photos {
				if batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: aiPhotoKey(photo.ImageURL, prefix), Label: "Attached outfit photo"}) {
					return batch.photos
				}
			}
		}
	}
	for _, item := range in.Items {
		batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(item, in.Owner), Label: fmt.Sprintf("Garment cover: %s (%s)", item.Name, item.ID)})
		if len(batch.photos) == maxNamingCovers {
			break
		}
	}
	return batch.photos
}
