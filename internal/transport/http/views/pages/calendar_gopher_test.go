package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitCalendarGopher(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	tee := service.Item{Name: "Market tee", Category: "Tops"}
	dressed := &service.OutfitDay{Day: day, OutfitName: "Market layers", Main: true, Items: []service.Item{tee}}
	belt := &service.OutfitDay{Day: day, OutfitName: "Belt only", Main: true, Items: []service.Item{{Name: "Leather Belt", Category: "Accessories"}}}

	tests := []struct {
		name    string
		in      pages.CalendarGopherInput
		label   string
		caption string
		absent  []string
	}{
		{
			name:    "an empty day holds the hanger",
			in:      pages.CalendarGopherInput{Day: day, Weather: &service.Weather{Code: 61}},
			label:   "Gopher holding an empty hanger",
			caption: "No outfit on this day",
			absent:  []string{"can&#39;t wear", "umbrella"},
		},
		{
			name:    "an outfit with nothing wearable says so",
			in:      pages.CalendarGopherInput{Day: day, Entry: belt},
			label:   "Gopher holding an empty hanger",
			caption: "The gopher can&#39;t wear Belt only",
			absent:  []string{"No outfit"},
		},
		{
			name:    "rain still shows on an outfit with nothing wearable",
			in:      pages.CalendarGopherInput{Day: day, Entry: belt, Weather: &service.Weather{Code: 61}},
			label:   "Gopher under an umbrella",
			caption: "The gopher can&#39;t wear Belt only",
			absent:  []string{"No outfit", "Leather Belt"},
		},
		{
			name:    "no forecast dresses the gopher plainly",
			in:      pages.CalendarGopherInput{Day: day, Entry: dressed},
			label:   "Gopher wearing Market tee",
			caption: "Market layers",
			absent:  []string{"No outfit", "can&#39;t wear"},
		},
		{
			name:    "rain adds the umbrella",
			in:      pages.CalendarGopherInput{Day: day, Entry: dressed, Weather: &service.Weather{Code: 61}},
			label:   "Gopher under an umbrella, wearing Market tee",
			caption: "Market layers",
		},
		{
			name:    "sun adds the sunglasses",
			in:      pages.CalendarGopherInput{Day: day, Entry: dressed, Weather: &service.Weather{Code: 0}},
			label:   "Gopher in sunglasses, wearing Market tee",
			caption: "Market layers",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			markup := render(t, pages.CalendarGopher(tt.in))

			assert.Contains(t, markup, `id="calendar-gopher" data-calendar-day="2026-12-31"`)
			assert.Contains(t, markup, `aria-label="`+tt.label+`"`)
			assert.Contains(t, markup, tt.caption)
			assert.Contains(t, markup, "Thursday 31 December")
			assert.NotContains(t, markup, "hx-swap-oob")
			for _, s := range tt.absent {
				assert.NotContains(t, markup, s)
			}
		})
	}
}

func TestUnitCalendarGopherOOB(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	markup := render(t, pages.CalendarGopher(pages.CalendarGopherInput{Day: day, OOB: true}))

	assert.Contains(t, markup, `id="calendar-gopher" data-calendar-day="2026-12-31" hx-swap-oob="outerHTML:#calendar-gopher[data-calendar-day=&#39;2026-12-31&#39;]"`)
}

func TestUnitCalendarGopherFollowsSelectedMain(t *testing.T) {
	t.Parallel()

	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	tuesday := monday.AddDate(0, 0, 1)
	entries := []service.OutfitDay{
		{Day: monday, OutfitName: "Market layers", Main: true, Items: []service.Item{{Name: "Market tee", Category: "Tops"}}},
		{Day: monday, OutfitName: "Evening layers", Items: []service.Item{{Name: "Evening blazer", Category: "Outerwear"}}},
	}
	try := map[string]service.OutfitSuggestion{
		tuesday.Format(time.DateOnly): {Outfit: service.Outfit{Name: "Suggested fit", Items: []service.Item{{Name: "Suggested chinos", Category: "Bottoms"}}}},
	}

	tests := []struct {
		name     string
		selected time.Time
		label    string
		absent   []string
	}{
		{name: "the main outfit dresses the gopher", selected: monday, label: "Gopher wearing Market tee", absent: []string{"Evening blazer"}},
		{name: "a suggestion alone leaves the hanger", selected: tuesday, label: "Gopher holding an empty hanger", absent: []string{"Suggested chinos", "Market tee"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := pages.CalendarView{Anchor: monday, Selected: tt.selected, Today: monday, Grid: pages.WeekGrid(monday), Days: entries, Tries: try}
			view.Month = pages.CalendarMonthInput{Month: monday, Week: monday, Today: monday}

			for _, c := range []struct {
				name   string
				markup string
				count  int
			}{
				{name: "page", markup: render(t, pages.Calendar(view)), count: 1},
				{name: "summary", markup: render(t, pages.CalendarSummary(view)), count: 1},
			} {
				portrait := gopherFragment(t, c.markup)
				assert.Equal(t, c.count, strings.Count(c.markup, `id="calendar-gopher"`), c.name)
				assert.Contains(t, portrait, `data-calendar-day="`+tt.selected.Format(time.DateOnly)+`"`, c.name)
				assert.Contains(t, portrait, `aria-label="`+tt.label+`"`, c.name)
				for _, s := range tt.absent {
					assert.NotContains(t, portrait, s, c.name)
				}
			}
		})
	}
}

func gopherFragment(t *testing.T, markup string) string {
	t.Helper()

	doc, err := html.Parse(strings.NewReader(markup))
	require.NoError(t, err)
	for n := range doc.Descendants() {
		if railTestAttr(n, "id") == "calendar-gopher" {
			var b strings.Builder
			require.NoError(t, html.Render(&b, n))
			return b.String()
		}
	}
	t.Fatal("no #calendar-gopher in markup")
	return ""
}
