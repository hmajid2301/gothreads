package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

type TripReviewer interface {
	ReviewTrip(context.Context, ai.TripReviewInput) (ai.TripSuggestion, error)
}

type TripVisualReview struct {
	Reviewer TripReviewer
	Photos   aiImageReader
}

func (s *TripService) WithVisualReview(in TripVisualReview) *TripService {
	s.visualReview = in
	return s
}

type tripReviewRequest struct {
	Owner    uuid.UUID
	Trip     Trip
	Days     []TripDay
	Wardrobe []Item
	Notes    string
}

type tripReviewAttempt struct {
	original  []TripDay
	proposed  ai.TripSuggestion
	pictured  map[uuid.UUID]string
	attempted bool
}

func (s *TripService) reviewTrip(ctx context.Context, in tripReviewRequest) tripReviewAttempt {
	var out tripReviewAttempt
	if s.visualReview.Reviewer == nil || s.visualReview.Photos == nil {
		return out
	}
	ctx, cancel := optionalJobPhotoContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return out
	}
	trip := in.Trip
	fixed := make(map[time.Time]bool)
	for _, day := range trip.Days {
		if len(day.ItemIDs) > 0 {
			fixed[day.Date] = true
		}
	}
	for _, day := range in.Days {
		if !fixed[day.Date] {
			out.original = append(out.original, day)
		}
	}
	if len(out.original) == 0 {
		return out
	}
	out.attempted = true
	var packed []uuid.UUID
	for _, piece := range trip.Pieces {
		if piece.Packed || piece.Worn || piece.Extra {
			packed = append(packed, piece.Item.ID)
		}
	}
	ids := tripReviewIDs(out.original, packed, trip.Days)
	current := tripDraftItems(in.Wardrobe)
	pictured := make(map[uuid.UUID]string)
	var batch aiPhotoBatch
	for _, id := range ids {
		item, ok := current[id]
		if !ok {
			continue
		}
		key := itemCoverKey(item, in.Owner)
		if batch.appendImage(ctx, storedAIPhoto{Reader: s.visualReview.Photos, Key: key, Label: fmt.Sprintf("Garment cover for item %s", id)}) {
			pictured[id] = key
		}
		if len(batch.photos) == maxAIPhotos {
			break
		}
	}
	if len(pictured) == 0 || ctx.Err() != nil {
		return out
	}
	var garments []Item
	for _, id := range ids {
		if item, ok := current[id]; ok {
			garments = append(garments, item)
		}
	}
	input := ai.TripReviewInput{Trip: tripSuggestionInput(trip, garments), Draft: ai.TripSuggestion{Notes: in.Notes}, Photos: batch.photos}
	for _, id := range packed {
		input.Packed = append(input.Packed, id.String())
	}
	for _, day := range out.original {
		input.Draft.Days = append(input.Draft.Days, tripReviewDay(day))
	}
	suggestion, err := s.visualReview.Reviewer.ReviewTrip(ctx, input)
	if err == nil && ctx.Err() == nil {
		out.proposed, out.pictured = suggestion, pictured
	}
	return out
}

func tripReviewDay(day TripDay) ai.TripSuggestionDay {
	out := ai.TripSuggestionDay{Date: day.Date.Format(time.DateOnly), Title: day.Title}
	for _, id := range day.ItemIDs {
		out.ItemIDs = append(out.ItemIDs, id.String())
	}
	return out
}

func tripReviewIDs(days []TripDay, packed []uuid.UUID, fixed []TripDay) []uuid.UUID {
	var ids []uuid.UUID
	for _, day := range days {
		ids = append(ids, day.ItemIDs...)
	}
	ids = append(ids, packed...)
	for _, day := range fixed {
		ids = append(ids, day.ItemIDs...)
	}
	return uniqueIDs(ids)
}

type tripReviewValidation struct {
	Original []TripDay
	Proposed []ai.TripSuggestionDay
	Allowed  map[uuid.UUID]Item
	Pictured map[uuid.UUID]string
}

func validateTripReview(trip Trip, in tripReviewValidation) ([]TripDay, bool) {
	if len(in.Original) == 0 || len(in.Proposed) != len(in.Original) {
		return nil, false
	}
	original := make(map[time.Time][]uuid.UUID, len(in.Original))
	for _, day := range in.Original {
		original[day.Date] = day.ItemIDs
	}
	for _, fixed := range trip.Days {
		if len(fixed.ItemIDs) > 0 {
			delete(original, fixed.Date)
		}
	}
	reviewed := validateTripDraft(trip, in.Proposed, in.Allowed)
	if len(reviewed) != len(in.Proposed) {
		return nil, false
	}
	for _, row := range in.Proposed {
		if len(uniqueTripRawIDs(row.ItemIDs)) != len(row.ItemIDs) {
			return nil, false
		}
	}
	for _, day := range reviewed {
		was, ok := original[day.Date]
		if !ok {
			return nil, false
		}
		for _, id := range day.ItemIDs {
			if !slices.Contains(was, id) && in.Pictured[id] == "" {
				return nil, false
			}
		}
		for _, id := range was {
			if in.Pictured[id] == "" && !slices.Contains(day.ItemIDs, id) {
				return nil, false
			}
		}
	}
	if tripReviewShoes(trip, reviewed, in.Allowed) > trip.Settings.EffectiveShoeCap() {
		return nil, false
	}
	return reviewed, true
}

func uniqueTripRawIDs(ids []string) map[uuid.UUID]bool {
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		seen[uuid.FromStringOrNil(id)] = true
	}
	return seen
}

func tripReviewShoes(trip Trip, days []TripDay, items map[uuid.UUID]Item) int {
	shoes := make(map[uuid.UUID]bool)
	pieces := make(map[uuid.UUID]Item, len(trip.Pieces))
	for _, piece := range trip.Pieces {
		item := piece.Item
		pieces[item.ID] = item
		if current, ok := items[item.ID]; ok {
			item = current
		}
		if item.Category == "Shoes" && (piece.Packed || piece.Extra || piece.Worn) {
			shoes[item.ID] = true
		}
	}
	for _, group := range [][]TripDay{trip.Days, days} {
		for _, day := range group {
			for _, id := range day.ItemIDs {
				item, ok := items[id]
				if !ok {
					item = pieces[id]
				}
				if item.Category == "Shoes" {
					shoes[id] = true
				}
			}
		}
	}
	return len(shoes)
}

func applyTripReview(result tripDraftResult, reviewed []TripDay, notes string) tripDraftResult {
	result.Days = slices.Clone(result.Days)
	for _, day := range reviewed {
		i := slices.IndexFunc(result.Days, func(existing TripDay) bool { return existing.Date.Equal(day.Date) })
		if i >= 0 {
			result.Days[i] = day
		}
	}
	result.Notes = shortTripDraftText(notes, 280)
	return result
}
