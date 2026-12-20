package pages

import (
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
