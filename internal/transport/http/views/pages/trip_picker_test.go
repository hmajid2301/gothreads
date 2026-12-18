package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTripPackingRowsAndExtraPicker(t *testing.T) {
	day := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	shirt := service.Item{ID: uuid.UUID{1}, Name: "Linen shirt", Category: "Tops", ImageURL: "/photos/linen.jpg"}
	shoes := service.Item{ID: uuid.UUID{2}, Name: "Sneakers", Category: "Shoes"}
	trousers := service.Item{ID: uuid.UUID{3}, Name: "Chinos", Category: "Bottoms"}
	extra := service.Item{ID: uuid.UUID{4}, Name: "Belt", Category: "Accessories"}
	available := service.Item{ID: uuid.UUID{5}, Name: "Spare socks", Category: "Accessories"}

	for _, tc := range []struct {
		name          string
		blank, packed bool
		available     bool
	}{
		{name: "incomplete plan with one unchecked outfit item", blank: true, available: true},
		{name: "complete plan with a packed outfit and no extra options", packed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			look := service.TripDay{Date: day, Title: "City walk", ItemIDs: []uuid.UUID{shirt.ID, shoes.ID, trousers.ID}}
			trip := service.Trip{ID: uuid.UUID{6}, Settings: service.TripSettings{Depart: day, Return: day}, Days: []service.TripDay{look}, Pieces: []service.TripPiece{
				{Item: shirt, Packed: tc.packed}, {Item: shoes, Worn: true}, {Item: trousers, Packed: true}, {Item: extra, Extra: true},
			}}
			if tc.blank {
				trip.Settings.Return = day.AddDate(0, 0, 1)
			}
			items := []service.Item{shirt, shoes, trousers, extra}
			if tc.available {
				items = append(items, available)
			}

			html := render(t, pages.TripWorkspace(pages.TripView{Trip: trip, Items: items, Packing: service.BuildPacking(trip)}))

			before, packing, found := strings.Cut(html, `id="trip-packing"`)
			require.True(t, found)
			assert.Contains(t, before, `alt="Linen shirt"`, "calendar-style trip preview")
			assert.Contains(t, packing, `alt="Linen shirt"`, "packing row thumbnail")
			assert.Contains(t, packing, "👟")
			if tc.blank {
				assert.Contains(t, packing, "1 day still needs an outfit")
				assert.Contains(t, packing, "1 planned item isn’t packed yet")
				assert.Contains(t, before, "Fill the rest")
			} else {
				assert.NotContains(t, packing, "still needs an outfit")
				assert.NotContains(t, packing, "isn’t packed yet")
				assert.NotContains(t, before, "Fill the rest")
			}
			_, form, found := strings.Cut(packing, `id="trip-extra-form"`)
			require.Equal(t, tc.available, found)
			if found {
				form, _, _ = strings.Cut(form, "</form>")
				assert.Contains(t, form, available.ID.String())
				for _, piece := range trip.Pieces {
					assert.NotContains(t, form, piece.Item.ID.String())
				}
			}
		})
	}
}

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
