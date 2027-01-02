package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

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

func TestUnitCalendarTripMarker(t *testing.T) {
	t.Parallel()

	today := time.Date(2027, 6, 7, 0, 0, 0, 0, time.UTC)
	week := pages.WeekGrid(today)
	trip := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Lisbon", Depart: today.AddDate(0, 0, 2), Return: today.AddDate(0, 0, 3)}
	view := pages.CalendarView{
		Anchor: today, Today: today, Selected: today, Grid: week, Trips: []service.TripSpan{trip},
		Month: pages.CalendarMonthInput{Month: today, Week: week[0], Today: today},
	}

	doc, err := html.Parse(strings.NewReader(render(t, pages.Calendar(view))))
	require.NoError(t, err)

	dateLinks := map[string]string{}
	cells := map[string]string{}
	for n := range doc.Descendants() {
		id := railTestAttr(n, "id")
		switch {
		case n.Data == "a" && n.Parent != nil && railTestAttr(n.Parent, "aria-label") == "Week dates":
			dateLinks[strings.TrimPrefix(railTestAttr(n, "href"), "/calendar?day=")] = nodeText(n)
		case strings.HasPrefix(id, "day-20"):
			var b strings.Builder
			require.NoError(t, html.Render(&b, n))
			cells[strings.TrimPrefix(id, "day-")] = b.String()
		}
	}
	require.Len(t, dateLinks, 7)
	require.Len(t, cells, 7)

	tests := []struct {
		name   string
		day    time.Time
		onTrip bool
	}{
		{name: "the day before the trip has no marker", day: today.AddDate(0, 0, 1)},
		{name: "the departure day is marked", day: trip.Depart, onTrip: true},
		{name: "the return day is marked", day: trip.Return, onTrip: true},
		{name: "the day after the trip has no marker", day: trip.Return.AddDate(0, 0, 1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			date := tt.day.Format(time.DateOnly)

			assert.Equal(t, tt.onTrip, strings.Contains(dateLinks[date], "✈"))
			assert.Equal(t, tt.onTrip, strings.Contains(dateLinks[date], "Lisbon trip"))
			assert.NotContains(t, cells[date], "✈", "the week card carries no trip band or chip")
			assert.NotContains(t, cells[date], "bg-info")
		})
	}
}

func TestUnitDayPaneTripMarker(t *testing.T) {
	t.Parallel()

	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	trip := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		trip    *pages.CalendarTrip
		want    []string
		missing []string
	}{
		{
			name:    "a trip day links the trip from the heading",
			trip:    &pages.CalendarTrip{ID: trip, Destination: "Lisbon"},
			want:    []string{"✈ Lisbon", `href="/trips/` + trip.String() + `"`},
			missing: []string{"Part of your", "open trip", "bg-info"},
		},
		{
			name:    "a day off the trip has no marker",
			missing: []string{"✈", "/trips/"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayPane(pages.DayPaneInput{Day: day, Cutoff: day.AddDate(0, 0, -3), Trip: tt.trip}))
			heading := html[:strings.Index(html, "</header>")]

			for _, s := range tt.want {
				assert.Contains(t, heading, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}
