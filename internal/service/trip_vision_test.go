package service

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/ai"
)

func TestUnitTripReviewRechecksAfterPhotoPreparation(t *testing.T) {
	for _, tt := range []struct {
		name   string
		budget time.Duration
		want   bool
	}{
		{"no usable photo still requires a recheck", time.Minute, true},
		{"short budget preserves time to finish", time.Second, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), tt.budget)
			defer cancel()
			service := TripService{visualReview: TripVisualReview{Reviewer: &ai.AIClient{}, Photos: struct{ aiImageReader }{}}}
			date := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

			got := service.reviewTrip(ctx, tripReviewRequest{Days: []TripDay{{Date: date}}})

			require.Equal(t, tt.want, got.attempted)
			require.Empty(t, got.proposed.Days)
		})
	}
}

func TestUnitTripReviewKeepsFixedDaysAndUnpicturedPieces(t *testing.T) {
	date := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	fixed := uuid.FromStringOrNil("11111111-1111-1111-1111-111111111111")
	original := uuid.FromStringOrNil("22222222-2222-2222-2222-222222222222")
	replacement := uuid.FromStringOrNil("33333333-3333-3333-3333-333333333333")
	unpictured := uuid.FromStringOrNil("44444444-4444-4444-4444-444444444444")
	cap := 1
	trip := Trip{Settings: TripSettings{Depart: date, Return: date.AddDate(0, 0, 1), ShoeCap: &cap}, Days: []TripDay{{Date: date, ItemIDs: []uuid.UUID{fixed}}}, Pieces: []TripPiece{{Item: Item{ID: fixed, Category: "Shoes"}, Packed: true}}}
	baseline := []TripDay{{Date: date.AddDate(0, 0, 1), ItemIDs: []uuid.UUID{original, unpictured}}}
	for _, tt := range []struct {
		name, date, category string
		ids                  []string
		want                 bool
	}{
		{"valid rearrangement", "2027-01-02", "Tops", []string{replacement.String(), unpictured.String()}, true},
		{"replaces fixed day", "2027-01-01", "Tops", []string{replacement.String(), unpictured.String()}, false},
		{"drops unpictured item", "2027-01-02", "Tops", []string{replacement.String()}, false},
		{"over shoe limit", "2027-01-02", "Shoes", []string{replacement.String(), unpictured.String()}, false},
		{"unknown ID", "2027-01-02", "Tops", []string{fixed.String(), unpictured.String()}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			allowed := map[uuid.UUID]Item{original: {ID: original}, replacement: {ID: replacement, Category: tt.category}, unpictured: {ID: unpictured}}
			actual, ok := validateTripReview(trip, tripReviewValidation{Original: baseline, Proposed: []ai.TripSuggestionDay{{Date: tt.date, Title: "New look", ItemIDs: tt.ids}}, Allowed: allowed, Pictured: map[uuid.UUID]string{original: "original", replacement: "replacement"}})
			require.Equal(t, tt.want, ok)
			if ok {
				require.Equal(t, []uuid.UUID{replacement, unpictured}, actual[0].ItemIDs)
			}
		})
	}
}
