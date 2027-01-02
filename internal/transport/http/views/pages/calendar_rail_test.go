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

func TestUnitCalendarWeekRail(t *testing.T) {
	t.Parallel()

	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	tuesday := monday.AddDate(0, 0, 1)
	entries := []service.OutfitDay{
		{Day: monday, OutfitName: "Market layers", Main: true, Status: service.OutfitDayWorn, Items: []service.Item{{Name: "Market tee", Category: "Tops"}}},
		{Day: monday, OutfitName: "Evening layers", Status: service.OutfitDayPlanned, Items: []service.Item{{Name: "Evening blazer", Category: "Outerwear"}}},
	}
	for _, tt := range []struct {
		name     string
		selected time.Time
		current  map[time.Time]string
	}{
		{name: "two persisted outfits", selected: monday, current: map[time.Time]string{monday: "true"}},
		{name: "empty day", selected: tuesday, current: map[time.Time]string{tuesday: "date"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := pages.CalendarView{Anchor: monday, Selected: tt.selected, Today: tuesday, Grid: pages.WeekGrid(monday), Days: entries}
			view.Month = pages.CalendarMonthInput{Month: monday.AddDate(0, 0, -6), Week: monday, Today: tuesday}
			markup := render(t, pages.Calendar(view))
			doc, err := html.Parse(strings.NewReader(markup))
			require.NoError(t, err)

			var controls []*html.Node
			var editors []*html.Node
			for n := range doc.Descendants() {
				switch id := railTestAttr(n, "id"); {
				case strings.HasPrefix(id, "day-edit-"):
					assert.Empty(t, editors, "all date controls must precede the editor")
					controls = append(controls, n)
				case id == "day-editor":
					editors = append(editors, n)
				}
			}
			require.Len(t, controls, 7)
			require.Len(t, editors, 1)
			for i, control := range controls {
				day := monday.AddDate(0, 0, i)
				assert.Equal(t, "a", control.Data)
				assert.Equal(t, "day-edit-"+day.Format(time.DateOnly), railTestAttr(control, "id"))
				assert.Contains(t, railTestAttr(control, "aria-label"), day.Format("Monday 2 January"))
				assert.Equal(t, tt.current[day], railTestAttr(control, "aria-current"), "aria-current on %s", day.Format(time.DateOnly))
			}
			for n := editors[0].Parent; n != nil; n = n.Parent {
				assert.NotEqual(t, "calendar-grid", railTestAttr(n, "id"))
				assert.False(t, strings.HasPrefix(railTestAttr(n, "id"), "day-"))
			}

			assert.Contains(t, markup, ">Market layers<", "the week shows the day's main outfit")
			assert.NotContains(t, markup, ">Evening layers<", "other outfits wait for the day pane")
			for _, text := range []string{"Market tee", `data-more-outfits`, ">+1<", ">Worn<", "＋ Log"} {
				assert.Contains(t, markup, text)
			}
			assert.Equal(t, 1, strings.Count(markup, "data-selected"), "only the selected day is outlined")
		})
	}
}

func TestUnitCalendarOverviewOrder(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name     string
		comingUp pages.CalendarComingUpInput
	}{
		{name: "days coming up", comingUp: pages.CalendarComingUpInput{Today: today}},
		{name: "coverage unavailable", comingUp: pages.CalendarComingUpInput{Today: today, Unavailable: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := pages.CalendarView{Anchor: today, Selected: today, Today: today, Grid: pages.WeekGrid(today), ComingUp: tt.comingUp}
			view.Month = pages.CalendarMonthInput{Month: today.AddDate(0, 0, -9), Week: view.Grid[0], Today: today}
			doc, err := html.Parse(strings.NewReader(render(t, pages.Calendar(view))))
			require.NoError(t, err)

			var asides []*html.Node
			comingUps := 0
			for n := range doc.Descendants() {
				if n.Data == "aside" && railTestAttr(n, "aria-label") == "Calendar overview" {
					asides = append(asides, n)
				}
				if railTestAttr(n, "id") == "calendar-coming-up" {
					comingUps++
				}
			}
			require.Len(t, asides, 1)
			assert.Equal(t, 1, comingUps)

			var order []string
			for n := range asides[0].Descendants() {
				if id := railTestAttr(n, "id"); id == "calendar-month" || id == "calendar-coming-up" {
					order = append(order, id)
				}
			}
			assert.Equal(t, []string{"calendar-month", "calendar-coming-up"}, order)
		})
	}
}

func railTestAttr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}
