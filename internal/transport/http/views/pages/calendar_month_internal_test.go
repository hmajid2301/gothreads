package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

	"gothreads/internal/service"
)

func TestUnitCalendarMonthWeeks(t *testing.T) {
	t.Parallel()

	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

	tests := []struct {
		name      string
		week      time.Time
		wantShown []time.Time
	}{
		{name: "the shown week is marked", week: day(12, 21), wantShown: []time.Time{day(12, 21)}},
		{name: "a week that starts in the month before is still marked", week: day(11, 30), wantShown: []time.Time{day(11, 30)}},
		{name: "a week that ends in the next month is still marked", week: day(12, 28), wantShown: []time.Time{day(12, 28)}},
		{name: "a week outside the month marks nothing", week: day(11, 16)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := CalendarMonthInput{Month: december, Week: tt.week, Today: day(12, 10)}
			doc := renderTestMonth(t, in)

			var dates, shown []time.Time
			for n := range doc.Descendants() {
				date := monthTestAttr(n, "data-month-day")
				if date == "" {
					continue
				}
				d, err := time.Parse(time.DateOnly, date)
				require.NoError(t, err)
				dates = append(dates, d)
				assert.Equal(t, "a", n.Data)
				assert.Equal(t, CalendarDayLink(d), monthTestAttr(n, "href"))
				assert.Equal(t, "Show "+d.Format("Monday 2 January"), monthTestAttr(n, "aria-label"))
				assert.Equal(t, d.Equal(in.Today), monthTestAttr(n, "aria-current") == "date")
				assert.Equal(t, d.Equal(in.Today), strings.Contains(monthTestAttr(n.FirstChild, "class"), "bg-primary"), "today is an orange circle")
				if monthTestHasAttr(n.Parent, "data-shown-week") {
					assert.Contains(t, strings.Fields(monthTestAttr(n.Parent, "class")), "bg-surface")
					shown = append(shown, d)
				} else {
					assert.NotContains(t, strings.Fields(monthTestAttr(n.Parent, "class")), "bg-surface")
				}
				if d.Month() != december.Month() {
					assert.Contains(t, strings.Fields(monthTestAttr(n, "class")), "text-muted-foreground", "out-of-month %s", date)
				}
			}
			require.Len(t, dates, 35)
			for i, d := range dates {
				assert.Equal(t, day(11, 30).AddDate(0, 0, i), d)
			}
			if len(tt.wantShown) == 0 {
				assert.Empty(t, shown)
				return
			}
			require.Len(t, shown, 7)
			for i, d := range shown {
				assert.Equal(t, tt.wantShown[0].AddDate(0, 0, i), d)
			}
		})
	}
}

func TestUnitCalendarMonthStatusMarkers(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	worn, planned, attention := today.AddDate(0, 0, -1), today.AddDate(0, 0, 5), today.AddDate(0, 0, -2)
	doc := renderTestMonth(t, CalendarMonthInput{
		Month:    today.AddDate(0, 0, -9),
		Week:     today.AddDate(0, 0, -3),
		Today:    today,
		Selected: planned,
		Days: []service.OutfitDay{
			{Day: worn, Status: service.OutfitDayWorn},
			{Day: planned, Status: service.OutfitDayPlanned},
			{Day: attention, Status: service.OutfitDayPlanned},
		},
	})

	dates := map[string]*html.Node{}
	var legend []string
	for n := range doc.Descendants() {
		if date := monthTestAttr(n, "data-month-day"); date != "" {
			dates[date] = n
		}
		if n.Data == "li" && monthTestAttr(n.Parent, "aria-label") == "Calendar key" {
			legend = append(legend, strings.TrimSpace(n.LastChild.Data))
		}
	}
	assert.Equal(t, []string{"worn", "planned", "needs a look", "today"}, legend)

	tests := []struct {
		name       string
		day        time.Time
		label      string
		want       []string
		dontWant   []string
		corner     bool
		isSelected bool
	}{
		{name: "worn is a mint tile", day: worn, label: "worn", want: []string{"bg-secondary", "text-ink"}, dontWant: []string{"border-dashed"}},
		{name: "planned is dashed and selected is outlined", day: planned, label: "planned", want: []string{"border-dashed", "outline-primary"}, dontWant: []string{"bg-secondary"}, isSelected: true},
		{name: "needs a look gets a butter corner", day: attention, label: "needs a look", want: []string{"border-dashed"}, dontWant: []string{"bg-secondary"}, corner: true},
		{name: "an empty day has no fill", day: today, want: []string{"border-transparent"}, dontWant: []string{"bg-secondary", "border-dashed"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link := dates[tt.day.Format(time.DateOnly)]
			require.NotNil(t, link)
			classes := strings.Fields(monthTestAttr(link, "class"))

			assert.Equal(t, tt.label, monthTestAttr(link, "data-day-status"))
			label := "Show " + tt.day.Format("Monday 2 January")
			if tt.label != "" {
				label += ", " + tt.label
			}
			assert.Equal(t, label, monthTestAttr(link, "aria-label"))
			for _, c := range tt.want {
				assert.Contains(t, classes, c)
			}
			for _, c := range tt.dontWant {
				assert.NotContains(t, classes, c)
			}
			assert.Equal(t, tt.isSelected, strings.Contains(monthTestAttr(link, "class"), "outline-primary"))

			var spans []*html.Node
			for c := range link.ChildNodes() {
				if c.Type == html.ElementNode {
					spans = append(spans, c)
				}
			}
			require.Equal(t, tt.corner, len(spans) == 2)
			if tt.corner {
				corner := spans[1]
				assert.Equal(t, "true", monthTestAttr(corner, "aria-hidden"))
				assert.Contains(t, strings.Fields(monthTestAttr(corner, "class")), "bg-highlight")
				assert.Equal(t, "!", corner.FirstChild.Data)
			}
		})
	}
}

func TestUnitCalendarMonthDayStatus(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	entry := func(day time.Time, status service.OutfitDayStatus, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, Status: status, Items: items}
	}
	past, future := today.AddDate(0, 0, -2), today.AddDate(0, 0, 2)
	due := today.AddDate(0, 0, 5)
	atRepair := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Desert Boots", Category: "Shoes", AtRepair: true, RepairDueOn: &due}
	dueWash := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 5, Threshold: 5}}

	tests := []struct {
		name    string
		day     time.Time
		entries []service.OutfitDay
		want    monthStatus
		label   string
	}{
		{name: "a day with nothing on it has no mark", day: past, want: monthEmpty},
		{name: "a worn day is worn", day: past, entries: []service.OutfitDay{entry(past, service.OutfitDayWorn)}, want: monthWorn, label: "worn"},
		{name: "a planned day is planned", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned)}, want: monthPlanned, label: "planned"},
		{
			name: "the main outfit decides when it was worn", day: past,
			entries: []service.OutfitDay{entry(past, service.OutfitDayWorn), entry(past, service.OutfitDayPlanned)}, want: monthWorn, label: "worn",
		},
		{
			name: "an unconfirmed main plan beside a worn outfit needs a look", day: past,
			entries: []service.OutfitDay{entry(past, service.OutfitDayPlanned), entry(past, service.OutfitDayWorn)}, want: monthAttention, label: "needs a look",
		},
		{name: "a past plan nobody confirmed needs a look", day: past, entries: []service.OutfitDay{entry(past, service.OutfitDayPlanned)}, want: monthAttention, label: "needs a look"},
		{name: "a plan with a piece at repair needs a look", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned, atRepair)}, want: monthAttention, label: "needs a look"},
		{name: "a soft tip alone stays planned", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned, dueWash)}, want: monthPlanned, label: "planned"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := dayStatus(tt.entries, tt.day, today)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.label, got.label())
		})
	}
}

func renderTestMonth(t *testing.T, in CalendarMonthInput) *html.Node {
	t.Helper()

	var buf strings.Builder
	require.NoError(t, CalendarMonth(in).Render(t.Context(), &buf))
	doc, err := html.Parse(strings.NewReader(buf.String()))
	require.NoError(t, err)
	return doc
}

func monthTestAttr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func monthTestHasAttr(n *html.Node, key string) bool {
	for _, attr := range n.Attr {
		if attr.Key == key {
			return true
		}
	}
	return false
}
