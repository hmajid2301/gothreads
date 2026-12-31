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
	}{
		{name: "two persisted outfits", selected: monday},
		{name: "empty day", selected: tuesday},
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
				assert.Equal(t, day.Equal(tt.selected), railTestAttr(control, "aria-current") == "date")
			}
			for n := editors[0].Parent; n != nil; n = n.Parent {
				assert.NotEqual(t, "calendar-grid", railTestAttr(n, "id"))
				assert.False(t, strings.HasPrefix(railTestAttr(n, "id"), "day-"))
			}

			main, second := strings.Index(markup, ">Market layers<"), strings.Index(markup, ">Evening layers<")
			assert.True(t, main >= 0 && second > main, "the persisted main outfit and then the second outfit must be shown")
			for _, text := range []string{"Market tee", "Evening blazer", "Worn</p>", ">Not confirmed<", "＋ Log"} {
				assert.Contains(t, markup, text)
			}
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
