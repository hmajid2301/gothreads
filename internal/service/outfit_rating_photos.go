package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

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
	outfitPrefix := fmt.Sprintf("outfit-photos/%s/", req.OutfitID)
	for i, photo := range photos {
		key := ratingPhotoKey(photo.ImageURL, outfitPrefix)
		if prepared := s.prepareRatingPhoto(ctx, key, fmt.Sprintf("Outfit photo %d", i+1)); prepared != nil {
			in.Photos = append(in.Photos, *prepared)
		}
	}
	itemPrefix := fmt.Sprintf("items/%s/", req.UserID)
	for _, item := range items {
		in.Items = append(in.Items, ai.ItemSummary{ID: item.ID.String(), Name: item.Name, Category: item.Category, Color: item.Color})
		key := ratingPhotoKey(item.ImageURL, itemPrefix)
		if key == "" {
			key = ratingPhotoKey(item.ImageURL, fmt.Sprintf("%sphotos/%s/", itemPrefix, item.ID))
		}
		if prepared := s.prepareRatingPhoto(ctx, key, fmt.Sprintf("Cover of %s", item.Name)); prepared != nil {
			in.Photos = append(in.Photos, *prepared)
		}
	}
	result, err := s.rater.RateOutfit(ctx, in)
	if err != nil {
		return OutfitRatingResult{}, fmt.Errorf("failed to rate outfit: %w", err)
	}
	rating := newOutfitRatingResult(result)
	rating.V = outfitRatingVersion
	rating.ItemIDs = state.ItemIDs
	rating.PhotoCount = len(in.Photos)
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

func ratingPhotoKey(url, prefix string) string {
	key, ok := strings.CutPrefix(url, imageProxyURL(""))
	if !ok || path.Clean(key) != key {
		return ""
	}
	name, ok := strings.CutPrefix(key, prefix)
	if !ok || name == "" || strings.ContainsAny(name, "/\\%?#") {
		return ""
	}
	return key
}

func (s *OutfitService) prepareRatingPhoto(ctx context.Context, key, label string) *ai.RatingPhoto {
	if key == "" || s.photos == nil {
		return nil
	}
	data, _, err := s.photos.GetImage(ctx, key)
	if err != nil {
		return nil
	}
	resized, err := imageprocessing.RatingImage(data)
	if err != nil {
		return nil
	}
	return &ai.RatingPhoto{Label: label, ContentType: resized.ContentType, Base64: base64.StdEncoding.EncodeToString(resized.Data)}
}
