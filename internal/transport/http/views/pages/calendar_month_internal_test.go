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
				if date := monthTestAttr(n, "data-month-day"); date != "" {
					d, err := time.Parse(time.DateOnly, date)
					require.NoError(t, err)
					dates = append(dates, d)
					assert.Equal(t, "a", n.Data)
					assert.Equal(t, CalendarDayLink(d), monthTestAttr(n, "href"))
					assert.Equal(t, "Show "+d.Format("Monday 2 January"), monthTestAttr(n, "aria-label"))
					assert.Equal(t, d.Equal(in.Today), monthTestAttr(n, "aria-current") == "date")
					assert.Equal(t, d.Equal(in.Today), strings.Contains(monthTestAttr(n.FirstChild, "class"), "bg-primary"))
					inShownWeek := strings.Contains(monthTestAttr(n.Parent, "class"), "bg-highlight")
					if inShownWeek {
						shown = append(shown, d)
					}
					if d.Month() != december.Month() && !inShownWeek {
						assert.Contains(t, strings.Fields(monthTestAttr(n.FirstChild, "class")), "text-muted-foreground", "out-of-month %s", date)
					}
				}
			}
			require.Len(t, dates, 35)
			for i, d := range dates {
				assert.Equal(t, day(11, 30).AddDate(0, 0, i), d)
			}
			if len(tt.wantShown) == 0 {
				assert.Empty(t, shown)
			} else {
				require.Len(t, shown, 7)
				for i, d := range shown {
					assert.Equal(t, tt.wantShown[0].AddDate(0, 0, i), d)
				}
			}
		})
	}
}

func TestUnitCalendarMonthStatusMarkers(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	worn, planned, attention := today.AddDate(0, 0, -1), today.AddDate(0, 0, 5), today.AddDate(0, 0, -2)
	doc := renderTestMonth(t, CalendarMonthInput{
		Month: today.AddDate(0, 0, -9),
		Week:  today.AddDate(0, 0, -3),
		Today: today,
		Days: []service.OutfitDay{
			{Day: worn, Status: service.OutfitDayWorn},
			{Day: planned, Status: service.OutfitDayPlanned},
			{Day: attention, Status: service.OutfitDayPlanned},
		},
	})

	dates := map[string]*html.Node{}
	legend := map[string]*html.Node{}
	for n := range doc.Descendants() {
		if date := monthTestAttr(n, "data-month-day"); date != "" {
			dates[date] = n
		}
		if n.Data == "li" && monthTestAttr(n.Parent, "aria-label") == "Calendar key" {
			legend[strings.TrimSpace(n.LastChild.Data)] = n.FirstChild
		}
	}
	require.Len(t, legend, 3)

	for _, tt := range []struct {
		day   time.Time
		label string
		glyph string
		style string
	}{
		{day: worn, label: "worn", glyph: "✓", style: "bg-secondary"},
		{day: planned, label: "planned", style: "border-dashed"},
		{day: attention, label: "needs attention", glyph: "!", style: "bg-highlight"},
		{day: today},
	} {
		t.Run(tt.day.Format(time.DateOnly)+" "+tt.label, func(t *testing.T) {
			link := dates[tt.day.Format(time.DateOnly)]
			require.NotNil(t, link)
			box := link.LastChild
			assert.Equal(t, tt.label, monthTestAttr(box, "data-day-status"))
			assert.Equal(t, "true", monthTestAttr(box, "aria-hidden"))
			assert.Contains(t, strings.Fields(monthTestAttr(box, "class")), "size-3.5")

			label := "Show " + tt.day.Format("Monday 2 January")
			if tt.label == "" {
				assert.Equal(t, label, monthTestAttr(link, "aria-label"))
				assert.Nil(t, box.FirstChild, "empty has a reserved box but no visible mark")
				return
			}
			assert.Equal(t, label+", "+tt.label, monthTestAttr(link, "aria-label"))
			legendBox := legend[tt.label]
			require.NotNil(t, legendBox)
			assert.Equal(t, "true", monthTestAttr(legendBox, "aria-hidden"))
			assert.Equal(t, monthTestAttr(box, "class"), monthTestAttr(legendBox, "class"))
			require.NotNil(t, box.FirstChild)
			require.NotNil(t, legendBox.FirstChild)
			assert.Equal(t, monthTestAttr(box.FirstChild, "class"), monthTestAttr(legendBox.FirstChild, "class"))
			for _, marker := range []*html.Node{box, legendBox} {
				mark := marker.FirstChild
				require.NotNil(t, mark)
				classes := strings.Fields(monthTestAttr(mark, "class"))
				assert.Contains(t, classes, "size-3")
				assert.Contains(t, classes, tt.style)
				if tt.glyph == "" {
					assert.Nil(t, mark.FirstChild)
				} else {
					require.NotNil(t, mark.FirstChild)
					assert.Equal(t, tt.glyph, mark.FirstChild.Data)
					assert.Contains(t, classes, "text-3xs", "glyph must fit the 12px badge")
					assert.NotContains(t, classes, "text-xs")
				}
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

	tests := []struct {
		name    string
		day     time.Time
		entries []service.OutfitDay
		want    monthStatus
		label   string
	}{
		{name: "a day with nothing on it has no mark", day: past, want: monthEmpty},
		{name: "a worn day gets a tick", day: past, entries: []service.OutfitDay{entry(past, service.OutfitDayWorn)}, want: monthWorn, label: "worn"},
		{name: "a planned day gets a dashed ring", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned)}, want: monthPlanned, label: "planned"},
		{
			name: "an unconfirmed plan beside a worn outfit still needs attention", day: past,
			entries: []service.OutfitDay{entry(past, service.OutfitDayPlanned), entry(past, service.OutfitDayWorn)}, want: monthAttention, label: "needs attention",
		},
		{name: "a past plan nobody confirmed needs attention", day: past, entries: []service.OutfitDay{entry(past, service.OutfitDayPlanned)}, want: monthAttention, label: "needs attention"},
		{name: "a plan with a piece at repair needs attention", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned, atRepair)}, want: monthAttention, label: "needs attention"},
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
