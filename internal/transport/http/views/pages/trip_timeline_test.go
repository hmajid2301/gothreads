package pages

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitTripPackingMode(t *testing.T) {
	date := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	next := date.AddDate(0, 0, 1)
	for _, tc := range []struct {
		view string
		uses int
	}{{"bag", 1}, {"day", 2}} {
		t.Run(tc.view, func(t *testing.T) {
			tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee"}
			shoes := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Boots"}
			trip := service.Trip{
				ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Depart: date, Return: next},
				Days:   []service.TripDay{{Date: date, ItemIDs: []uuid.UUID{tee.ID, shoes.ID}}, {Date: next, ItemIDs: []uuid.UUID{tee.ID}}},
				Pieces: []service.TripPiece{{Item: tee, Packed: true}, {Item: shoes, Worn: true}},
			}
			var html strings.Builder
			require.NoError(t, TripWorkspace(TripView{Trip: trip, Packing: service.BuildPacking(trip), Mode: "packing", PackingView: tc.view}).Render(t.Context(), &html))
			require.Equal(t, tc.uses, strings.Count(html.String(), `aria-pressed="true"`))
			require.Contains(t, html.String(), "✈ wear Thu")
		})
	}
}

func TestUnitTripTimeline(t *testing.T) {
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		day    service.TripDay
		text   []string
		hidden string
	}{
		{name: "confirmed", day: service.TripDay{OutfitID: uuid.Must(uuid.NewV7()), Title: "Dinner"}, text: []string{"Dinner", "Swap for another outfit", "Clear day"}, hidden: "✨ proposed"},
		{name: "proposed", day: service.TripDay{Proposed: true, Title: "Walk"}, text: []string{"✨ proposed", "✓ Keep", "✓ Confirm 1"}},
		{name: "empty", text: []string{"Pick saved", "🧩 Build", "✨ Fill 1 day"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.day.Date = day
			trip := service.Trip{ID: uuid.Must(uuid.NewV7()), Days: []service.TripDay{tc.day}, Settings: service.TripSettings{Depart: day, Return: day}}
			var html strings.Builder
			require.NoError(t, TripWorkspace(TripView{Trip: trip}).Render(t.Context(), &html))
			for _, text := range tc.text {
				require.Contains(t, html.String(), text)
			}
			if tc.hidden != "" {
				require.NotContains(t, html.String(), tc.hidden)
			}
		})
	}
}

func TestUnitTripSummaryRow(t *testing.T) {
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy tee", Category: "Tops", ColorSwatch: "Navy", ImageURL: "/img/tee.png"}
	pjs := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Striped PJs", Category: "Tops", ColorSwatch: "Brown", ImageURL: "/img/pjs.png"}
	outfitID := uuid.Must(uuid.NewV7())
	outfitHref := fmt.Sprintf(`href="/outfits/%s"`, outfitID)
	for _, tc := range []struct {
		name       string
		day        service.TripDay
		links      int
		text       []string
		hiddenText []string
	}{
		{
			name:       "calendar day",
			day:        service.TripDay{OutfitID: outfitID, Title: "City walk", OutfitItemIDs: []uuid.UUID{tee.ID}, ItemIDs: []uuid.UUID{tee.ID, pjs.ID}},
			links:      2,
			text:       []string{"City walk", "Navy tee"},
			hiddenText: []string{"Striped PJs", "flex-1 bg-swatch-"},
		},
		{
			name:       "proposed day",
			day:        service.TripDay{Proposed: true, Title: "Walk", ItemIDs: []uuid.UUID{tee.ID}},
			text:       []string{"Walk", "Edit proposed look", "✓ Keep", "Navy tee"},
			hiddenText: []string{"/outfits/", "flex-1 bg-swatch-"},
		},
		{
			name:  "archived main",
			day:   service.TripDay{OutfitID: outfitID, Title: "Old favourite", ItemIDs: []uuid.UUID{pjs.ID}},
			links:      1,
			text:       []string{"Old favourite"},
			hiddenText: []string{"Striped PJs"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.day.Date = day
			trip := service.Trip{
				ID:       uuid.Must(uuid.NewV7()),
				Settings: service.TripSettings{Depart: day, Return: day},
				Days:     []service.TripDay{tc.day},
				Pieces:   []service.TripPiece{{Item: tee}, {Item: pjs}},
			}
			var html strings.Builder

			require.NoError(t, TripWorkspace(TripView{Trip: trip, Packing: service.BuildPacking(trip)}).Render(t.Context(), &html))

			row := tripDayRow(t, html.String(), day)
			require.GreaterOrEqual(t, strings.Count(row, outfitHref), tc.links)
			if tc.links == 0 {
				require.NotContains(t, row, outfitHref)
			}
			for _, text := range tc.text {
				require.Contains(t, row, text)
			}
			for _, text := range tc.hiddenText {
				require.NotContains(t, row, text)
			}
			require.NotContains(t, row, "rounded-full border px-2.5", "item pills are gone")
		})
	}
}

func TestUnitTripDayPickerShowsColourBar(t *testing.T) {
	day := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy tee", Category: "Tops", ColorSwatch: "Navy"}
	outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Items: []service.Item{tee}}
	var html strings.Builder
	picker := TripPicker{Date: day, Trip: service.Trip{ID: uuid.Must(uuid.NewV7())}, Options: []TripPickerOption{{Outfit: outfit, InBag: 1}}}
	require.NoError(t, TripDayPicker(picker).Render(t.Context(), &html))
	require.Contains(t, html.String(), "flex-1 bg-swatch-navy")
}

func tripDayRow(t *testing.T, html string, day time.Time) string {
	t.Helper()

	start := strings.Index(html, fmt.Sprintf(`<article id="%s"`, TripDayAnchor(day)))
	require.GreaterOrEqual(t, start, 0, "day row not rendered")
	end := strings.Index(html[start:], "</article>")
	require.GreaterOrEqual(t, end, 0)
	return html[start : start+end]
}
