package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTripWashPromptOnHome(t *testing.T) {
	trip := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name    string
		prompt  *service.TripWashPrompt
		want    []string
		missing []string
	}{
		{
			name:   "after a trip",
			prompt: &service.TripWashPrompt{TripID: trip, Destination: "Lisbon", ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}},
			want: []string{
				`id="trip-wash-prompt"`, "Back from Lisbon: 2 items worn",
				`hx-post="/trips/` + trip.String() + `/wash-prompt/wash"`, "Mark all washed",
				`href="/wardrobe?due=1"`, "Pick which",
				`hx-post="/trips/` + trip.String() + `/wash-prompt/dismiss"`, `aria-label="Dismiss"`,
			},
		},
		{name: "no prompt", missing: []string{"trip-wash-prompt", "Back from"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var html strings.Builder
			view := pages.HomeView{Today: time.Date(2027, 6, 20, 0, 0, 0, 0, time.UTC), TripWash: tc.prompt}
			require.NoError(t, pages.Home(view).Render(t.Context(), &html))
			for _, text := range tc.want {
				require.Contains(t, html.String(), text)
			}
			for _, text := range tc.missing {
				require.NotContains(t, html.String(), text)
			}
		})
	}
}

func TestUnitTripPageWashPrompt(t *testing.T) {
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	trip := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Destination: "Lisbon", Depart: day, Return: day}}
	var html strings.Builder
	view := pages.TripView{Trip: trip, WashPrompt: &service.TripWashPrompt{TripID: trip.ID, Destination: "Lisbon", ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}}}
	require.NoError(t, pages.TripWorkspace(view).Render(t.Context(), &html))
	require.Contains(t, html.String(), "Back from Lisbon: 1 item worn")
}

func TestUnitCalendarTripBand(t *testing.T) {
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	today := day.AddDate(0, 0, -3)
	trip := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name    string
		in      pages.DayCellInput
		want    []string
		missing []string
	}{
		{
			name: "first trip day shows the chip",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Trip: &pages.CalendarTrip{ID: trip, Destination: "Lisbon", First: true}},
			want: []string{"bg-info", "✈ Lisbon", `href="/trips/` + trip.String() + `"`},
		},
		{
			name:    "later trip day has the band only",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Trip: &pages.CalendarTrip{ID: trip, Destination: "Lisbon"}},
			want:    []string{"bg-info", `title="Lisbon trip"`},
			missing: []string{"✈ Lisbon"},
		},
		{
			name:    "day outside a trip",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true},
			missing: []string{"bg-info", "✈"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var html strings.Builder
			require.NoError(t, pages.DayCell(tc.in).Render(t.Context(), &html))
			for _, text := range tc.want {
				require.Contains(t, html.String(), text)
			}
			for _, text := range tc.missing {
				require.NotContains(t, html.String(), text)
			}
		})
	}
}

func TestUnitDayEditorTripLine(t *testing.T) {
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	trip := uuid.Must(uuid.NewV7())
	var html strings.Builder
	in := pages.DayEditorInput{Day: day, WornCutoff: day.AddDate(0, 0, -3), Trip: &pages.CalendarTrip{ID: trip, Destination: "Lisbon"}}
	require.NoError(t, pages.DayEditor(in).Render(t.Context(), &html))
	require.Contains(t, html.String(), "Part of your Lisbon trip")
	require.Contains(t, html.String(), `href="/trips/`+trip.String()+`"`)
}
