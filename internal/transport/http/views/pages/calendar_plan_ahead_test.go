package pages

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitCalendarPlanAheadDates(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	on := func(offset int) time.Time { return today.AddDate(0, 0, offset) }
	entry := func(offset int) service.OutfitDay {
		return service.OutfitDay{Day: on(offset), OutfitName: "Planned", Status: service.OutfitDayPlanned}
	}
	through := func(from, to int) []service.OutfitDay {
		var days []service.OutfitDay
		for i := from; i <= to; i++ {
			days = append(days, entry(i))
		}
		return days
	}

	tests := []struct {
		name string
		days []service.OutfitDay
		want []time.Time
	}{
		{name: "an empty calendar offers today and the next two days", want: []time.Time{on(0), on(1), on(2)}},
		{name: "occupied dates are skipped and gaps are offered", days: []service.OutfitDay{entry(0), entry(1), entry(3)}, want: []time.Time{on(2), on(4), on(5)}},
		{name: "a worn entry occupies its date like a plan", days: []service.OutfitDay{{Day: on(0), Status: service.OutfitDayWorn}}, want: []time.Time{on(1), on(2), on(3)}},
		{name: "a past entry does not shift the window", days: []service.OutfitDay{entry(-1), entry(-3)}, want: []time.Time{on(0), on(1), on(2)}},
		{name: "the last included date is today plus fifteen", days: through(0, 14), want: []time.Time{on(15)}},
		{name: "the first excluded date is today plus sixteen", days: through(0, 15)},
		{name: "a full window offers nothing", days: append(through(0, 15), entry(16))},
		{name: "at most three dates are offered", days: []service.OutfitDay{entry(5)}, want: []time.Time{on(0), on(1), on(2)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := CalendarPlanAheadInput{Today: today, Days: tt.days}.dates()

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCalendarPlanAhead(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	trip := uuid.Must(uuid.NewV7())
	try := service.OutfitSuggestion{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Airport Comfy"}, Reason: "Last worn 63 days ago"}

	tests := []struct {
		name   string
		in     CalendarPlanAheadInput
		want   []string
		absent []string
	}{
		{
			name: "rows link to the canonical date selection",
			in:   CalendarPlanAheadInput{Today: today},
			want: []string{
				`id="calendar-plan-ahead"`, ">Plan ahead</h2>",
				`data-plan-ahead-date="2026-12-31"`, `data-plan-ahead-date="2027-01-01"`, `data-plan-ahead-date="2027-01-02"`,
				`href="/calendar?day=2027-01-01"`, `hx-get="/calendar?day=2027-01-01"`, `hx-target="#calendar-page"`, `hx-push-url="true"`,
				">Today</span>", "Friday 1 January",
				`id="plan-ahead-pick-2027-01-01"`, "data-plan-ahead-open", `hx-get="/calendar/days/2027-01-01/outfits?plan_ahead=1"`,
				`hx-target="#calendar-plan-picker"`, `aria-label="Pick outfit for Friday 1 January"`, ">Pick outfit</button>",
				`:hx-vals="JSON.stringify({ today })"`,
			},
			absent: []string{"hx-swap-oob", "data-plan-ahead-try", "hx-post", "try="},
		},
		{
			name: "only a date with an exact try shows it",
			in: CalendarPlanAheadInput{Today: today, Days: []service.OutfitDay{{Day: today.AddDate(0, 0, 2)}}, Tries: map[string]service.OutfitSuggestion{
				"2027-01-01": try,
				"2027-01-02": {Outfit: service.Outfit{Name: "Covered Day"}},
			}},
			want: []string{
				"data-plan-ahead-try", "Airport Comfy", "Last worn 63 days ago", `data-plan-ahead-date="2027-01-03"`,
				`id="plan-ahead-try-2027-01-01"`, fmt.Sprintf(`hx-get="/calendar/days/2027-01-01/outfits?plan_ahead=1&amp;try=%s"`, try.Outfit.ID),
				`aria-label="Plan Airport Comfy for Friday 1 January"`, `aria-label="Pick outfit for Friday 1 January"`,
			},
			absent: []string{"Covered Day", `data-plan-ahead-date="2027-01-02"`},
		},
		{
			name: "a date on a trip links to it",
			in: CalendarPlanAheadInput{Today: today, Trips: []service.TripSpan{
				{ID: trip, Destination: "Lisbon", Depart: today.AddDate(0, 0, 1), Return: today.AddDate(0, 0, 4)},
			}},
			want: []string{`href="/trips/` + trip.String() + `"`, "✈ Lisbon"},
		},
		{
			name:   "nothing to plan keeps the root for later refreshes",
			in:     CalendarPlanAheadInput{Today: today, Days: fullWindow(today)},
			want:   []string{`id="calendar-plan-ahead"`, "Every day through Friday 15 January has an outfit."},
			absent: []string{"data-plan-ahead-date"},
		},
		{
			name:   "an unavailable calendar omits the content but keeps the root",
			in:     CalendarPlanAheadInput{Today: today, Unavailable: true},
			want:   []string{`id="calendar-plan-ahead"`, "hidden"},
			absent: []string{"Plan ahead", "data-plan-ahead-date", "Every day"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := renderPlanAhead(t, tt.in)

			for _, s := range tt.want {
				assert.Contains(t, got, s)
			}
			for _, s := range tt.absent {
				assert.NotContains(t, got, s)
			}
		})
	}
}

func TestUnitCalendarPlanAheadOOB(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	in := CalendarPlanAheadInput{Today: today, Week: WeekGrid(today)[0]}

	page := renderPlanAhead(t, in)
	in.OOB = true
	summary := renderPlanAhead(t, in)

	assert.NotContains(t, page, "hx-swap-oob")
	assert.Contains(t, summary, `hx-swap-oob="outerHTML:#calendar-page[data-calendar-week=&#39;2026-12-28&#39;] #calendar-plan-ahead"`)
}

func TestUnitCalendarPlanAheadModal(t *testing.T) {
	t.Parallel()

	monday := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	selected := monday.AddDate(0, 0, 3)
	view := CalendarView{Anchor: monday, Selected: selected, Today: selected, Grid: WeekGrid(monday)}
	view.Month = CalendarMonthInput{Month: monday, Week: monday, Today: selected}
	view.PlanAhead = CalendarPlanAheadInput{Today: selected}

	var buf strings.Builder
	require.NoError(t, Calendar(view).Render(t.Context(), &buf))
	page := buf.String()

	assert.Equal(t, 1, strings.Count(page, `id="calendar-plan-picker"`))
	assert.Equal(t, 1, strings.Count(page, `id="day-editor"`))
	assert.Equal(t, 1, strings.Count(page, `aria-labelledby="calendar-plan-picker-title"`), "one planning dialog, named by its date heading")
	assert.True(t, strings.Contains(page, "calendar-plan-ahead-changed[detail.date === &#39;2026-12-31&#39;] from:body"), "the editor reloads only for its own date")
	assert.False(t, strings.Contains(page, "calendar-plan-ahead-changed from:body"), "no unfiltered plan ahead listener")
	assert.Contains(t, page, "htmx.trigger(filters, &#39;htmx:abort&#39;);\n\t\tthis.$refs.body.replaceChildren()", "closing aborts a pending filter request before clearing the picker")
}

func renderPlanAhead(t *testing.T, in CalendarPlanAheadInput) string {
	t.Helper()

	var buf strings.Builder
	require.NoError(t, CalendarPlanAhead(in).Render(t.Context(), &buf))
	return buf.String()
}

func fullWindow(today time.Time) []service.OutfitDay {
	days := make([]service.OutfitDay, service.ForecastDays)
	for i := range days {
		days[i] = service.OutfitDay{Day: today.AddDate(0, 0, i)}
	}
	return days
}
