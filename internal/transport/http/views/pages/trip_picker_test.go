package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTripPickerFilters(t *testing.T) {
	t.Parallel()

	day := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	starred := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Starred linen", Favourite: true, Seasons: []string{"summer"}}
	wool := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool jumper", Seasons: []string{"winter"}}
	plain := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Plain tee"}
	beach := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Beach fit", Favourite: true, Seasons: []string{"summer"}}
	ski := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Ski fit", Seasons: []string{"winter"}}
	trip := service.Trip{
		ID:          uuid.Must(uuid.NewV7()),
		PlanVersion: 1,
		Settings:    service.TripSettings{Destination: "Lisbon", Depart: day, Return: day},
		Days:        []service.TripDay{{Date: day, ItemIDs: []uuid.UUID{plain.ID}}},
		Pieces:      []service.TripPiece{{Item: plain}},
	}
	base := pages.TripView{Trip: trip, EditDay: "2027-06-12", Items: []service.Item{starred, wool, plain}, Outfits: []service.Outfit{beach, ski}}

	tests := []struct {
		name    string
		pick    service.OutfitFilter
		want    []string
		notWant []string
	}{
		{
			name: "no filter lists everything and offers filter links",
			want: []string{"Starred linen", "Wool jumper", "Plain tee", "Beach fit", "Ski fit", `aria-label="Filter wardrobe pieces and outfits"`, "?day=2027-06-12&amp;fav=1#trip-day-2027-06-12"},
		},
		{
			name:    "favourites narrows pieces and outfits",
			pick:    service.OutfitFilter{Favourite: true},
			want:    []string{"Starred linen", "Beach fit"},
			notWant: []string{"Wool jumper", "Ski fit"},
		},
		{
			name:    "season narrows pieces and outfits",
			pick:    service.OutfitFilter{Season: "winter"},
			want:    []string{"Wool jumper", "Ski fit"},
			notWant: []string{"Starred linen", "Beach fit"},
		},
		{
			name: "the look's current untagged piece stays selectable under a filter",
			pick: service.OutfitFilter{Season: "winter"},
			want: []string{"Plain tee"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := base
			view.Pick = tt.pick
			html := render(t, pages.TripPage(view))
			// Scope to the look editor: the extras picker elsewhere lists the whole wardrobe.
			start := strings.Index(html, "Plan this look")
			end := strings.Index(html, `id="trip-packing"`)
			if start >= 0 && end > start {
				html = html[start:end]
			}
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
