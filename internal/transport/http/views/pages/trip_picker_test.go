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
				assert.Contains(t, before, "✨ Fill 1 day")
			} else {
				assert.NotContains(t, packing, "still needs an outfit")
				assert.NotContains(t, packing, "isn’t packed yet")
				assert.NotContains(t, before, "✨ Fill")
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

func TestUnitTripDayPickerPreviewIsAThumbnail(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.UUID{1}, Name: "Tee", Category: "Tops", ImageURL: "/img/tee.png"}
	jeans := service.Item{ID: uuid.UUID{2}, Name: "Jeans", Category: "Bottoms", ImageURL: "/img/jeans.png"}
	outfit := service.Outfit{ID: uuid.UUID{3}, Name: "Weekend", Items: []service.Item{tee, jeans}}
	day := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)

	html := render(t, pages.TripDayPicker(pages.TripPicker{Date: day, Options: []pages.TripPickerOption{{Outfit: outfit, InBag: 1}}}))

	_, option, found := strings.Cut(html, `name="outfit_id"`)
	require.True(t, found)
	thumb, text, found := strings.Cut(option, "Weekend")
	require.True(t, found)
	assert.Contains(t, thumb, `<span class="w-24 shrink-0"><span class="relative block w-full`, "preview sits in a fixed-width thumbnail")
	assert.Contains(t, thumb, `alt="Tee"`)
	assert.Contains(t, text, "1 of 2 in bag")
}
