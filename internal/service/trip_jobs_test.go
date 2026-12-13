package service

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"
)

func TestUnitTripDraftProjection(t *testing.T) {
	old, extra, newShoe, retained := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	first := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	second, third := first.AddDate(0, 0, 1), first.AddDate(0, 0, 2)
	trip := Trip{Settings: TripSettings{Bag: TripBagCarryOn}, Days: []TripDay{
		{Date: first, Title: "Manual", ItemIDs: []uuid.UUID{old}},
		{Date: third, Title: "Retained", ItemIDs: []uuid.UUID{retained}},
	}, Pieces: []TripPiece{
		{Item: Item{ID: old, Category: "Shoes"}, Worn: true},
		{Item: Item{ID: extra, Category: "Shoes"}, Extra: true, Packed: true},
		{Item: Item{ID: retained, Category: "Tops"}, Packed: true},
	}}
	days := []TripDay{{Date: first, Title: "Replace", ItemIDs: []uuid.UUID{newShoe}}, {Date: second, Title: "Fill", ItemIDs: []uuid.UUID{newShoe}}}
	for _, tt := range []struct {
		name               string
		replace            bool
		count, shoes, worn int
		over               bool
	}{
		{"fill empty", false, 1, 3, 1, true}, {"replace occupied", true, 2, 2, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			preview := projectTripDraft(trip, days, []Item{{ID: newShoe, Category: "Shoes"}}, tt.replace)
			require.Len(t, preview.Changes, tt.count)
			require.Equal(t, tt.shoes, preview.Packing.Shoes)
			require.Equal(t, tt.worn, preview.Packing.ShoesWorn)
			require.Equal(t, tt.over, preview.Packing.OverShoeCap)
			require.Equal(t, 2, preview.Packing.Packed)
			require.Equal(t, "Manual", trip.Days[0].Title)
		})
	}
}
