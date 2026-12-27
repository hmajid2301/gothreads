package components_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitNewWearGrid(t *testing.T) {
	t.Parallel()

	sat := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		in    components.WearGridInput
		check func(t *testing.T, v components.WearGridView)
	}{
		{
			name: "recent mode shows 12 Monday-first weeks ending this week, the oldest 4 only on desktop",
			in:   components.WearGridInput{Today: sat},
			check: func(t *testing.T, v components.WearGridView) {
				t.Helper()
				assert.True(t, v.Recent)
				assert.Empty(t, v.Month)
				require.Len(t, v.Weeks, 12)
				assert.Equal(t, gridDay(2026, 10, 5), v.Weeks[0][0].Day)
				last := v.Weeks[11]
				require.Len(t, last, 7)
				assert.Equal(t, gridDay(2026, 12, 21), last[0].Day)
				assert.True(t, last[5].Today)
				assert.False(t, last[5].Future)
				assert.True(t, last[6].Future)
				for w, week := range v.Weeks {
					assert.Equal(t, w < 4, week[0].Older, w)
				}
				assert.Equal(t, 11*7+5, v.Focus)
				assert.Equal(t, 11*7+5, last[5].Index)
			},
		},
		{
			name: "counts wears per day and marks twice",
			in: components.WearGridInput{Today: sat, Wears: []service.WearEvent{
				{WornOn: gridDay(2026, 12, 24), OutfitName: "Weekday Uniform"},
				{WornOn: gridDay(2026, 12, 24)},
				{WornOn: gridDay(2026, 12, 22)},
				{WornOn: gridDay(2025, 1, 2)},
			}},
			check: func(t *testing.T, v components.WearGridView) {
				t.Helper()
				thu := v.Weeks[11][3]
				assert.Equal(t, 2, thu.Count)
				assert.Len(t, thu.Wears, 2)
				assert.Equal(t, 1, v.Weeks[11][1].Count)
				assert.Equal(t, 0, v.Weeks[11][0].Count)
			},
		},
		{
			name: "month mode covers the weeks of that month and marks days outside it",
			in:   components.WearGridInput{Today: sat, Month: gridDay(2026, 3, 1)},
			check: func(t *testing.T, v components.WearGridView) {
				t.Helper()
				assert.False(t, v.Recent)
				assert.Equal(t, "2026-03", v.Month)
				assert.Equal(t, "March 2026", v.Title)
				require.Len(t, v.Weeks, 6)
				assert.Equal(t, gridDay(2026, 2, 23), v.Weeks[0][0].Day)
				assert.True(t, v.Weeks[0][0].Outside)
				assert.False(t, v.Weeks[0][6].Outside)
				assert.Equal(t, gridDay(2026, 3, 1), v.Weeks[0][6].Day)
				assert.Equal(t, gridDay(2026, 3, 31), v.Weeks[5][1].Day)
				assert.True(t, v.Weeks[5][2].Outside)
				for _, week := range v.Weeks {
					assert.False(t, week[0].Older)
				}
				assert.Equal(t, 6, v.Focus)
			},
		},
		{
			name: "months list the current year with counts, future months flagged and the shown month current",
			in: components.WearGridInput{Today: sat, Month: gridDay(2026, 3, 1), Wears: []service.WearEvent{
				{WornOn: gridDay(2026, 3, 2)},
				{WornOn: gridDay(2026, 3, 9)},
				{WornOn: gridDay(2026, 12, 1)},
				{WornOn: gridDay(2025, 3, 2)},
			}},
			check: func(t *testing.T, v components.WearGridView) {
				t.Helper()
				require.Len(t, v.Months, 12)
				assert.Equal(t, 2026, v.Year)
				assert.Equal(t, 2, v.Months[2].Count)
				assert.True(t, v.Months[2].Current)
				assert.False(t, v.Months[11].Current)
				assert.Equal(t, 1, v.Months[11].Count)
				assert.Equal(t, 0, v.Months[0].Count)
				assert.False(t, v.Months[11].Future)
			},
		},
		{
			name: "months after this one are future",
			in:   components.WearGridInput{Today: gridDay(2026, 6, 10)},
			check: func(t *testing.T, v components.WearGridView) {
				t.Helper()
				assert.False(t, v.Months[5].Future)
				assert.True(t, v.Months[6].Future)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, components.NewWearGrid(tt.in))
		})
	}
}

func TestUnitWearGridCaption(t *testing.T) {
	t.Parallel()

	sat := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		dates []time.Time
		want  string
	}{
		{name: "no wears", want: ""},
		{
			name:  "one clear weekday with eight wears",
			dates: append(weekdays(gridDay(2026, 6, 1), 6), gridDay(2026, 6, 3), gridDay(2026, 6, 4)),
			want:  "Mostly Mondays",
		},
		{
			name:  "two weekdays lead together",
			dates: append(weekdays(gridDay(2026, 6, 1), 4), weekdays(gridDay(2026, 6, 2), 4)...),
			want:  "Mostly Mondays and Tuesdays",
		},
		{
			name:  "the busier day comes first",
			dates: append(weekdays(gridDay(2026, 6, 5), 5), weekdays(gridDay(2026, 6, 2), 4)...),
			want:  "Mostly Fridays and Tuesdays",
		},
		{
			name:  "no lead when spread out",
			dates: append(append(weekdays(gridDay(2026, 6, 1), 3), weekdays(gridDay(2026, 6, 2), 3)...), weekdays(gridDay(2026, 6, 3), 3)...),
			want:  "",
		},
		{
			name:  "fewer than eight wears says nothing about weekdays",
			dates: weekdays(gridDay(2026, 6, 1), 7),
			want:  "",
		},
		{
			name:  "streak counts weeks back from this week",
			dates: []time.Time{gridDay(2026, 12, 21), gridDay(2026, 12, 15), gridDay(2026, 12, 8), gridDay(2026, 11, 24)},
			want:  "3-week streak",
		},
		{
			name:  "streak still counts when this week has no wear yet",
			dates: []time.Time{gridDay(2026, 12, 15), gridDay(2026, 12, 8)},
			want:  "2-week streak",
		},
		{
			name:  "one week is not a streak",
			dates: []time.Time{gridDay(2026, 12, 22)},
			want:  "",
		},
		{
			name:  "weekday and streak together",
			dates: append(weekdays(gridDay(2026, 10, 26), 9), gridDay(2026, 12, 23)),
			want:  "Mostly Mondays · 9-week streak",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wears := make([]service.WearEvent, len(tt.dates))
			for i, d := range tt.dates {
				wears[i] = service.WearEvent{WornOn: d}
			}

			assert.Equal(t, tt.want, components.NewWearGrid(components.WearGridInput{Today: sat, Wears: wears}).Caption)
		})
	}
}

func TestUnitWearGrid(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	sat := gridDay(2026, 12, 26)
	shirt := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Chambray Work Shirt"}
	jeans := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Dark Selvedge Jeans"}

	tests := []struct {
		name    string
		in      components.WearGridInput
		want    []string
		missing []string
		match   []string
		counts  map[string]int
	}{
		{
			name: "recent weeks are one keyboard grid with a single tab stop",
			in:   components.WearGridInput{ItemID: itemID, Today: sat},
			want: []string{
				`role="grid"`, "Last 12 weeks", "Last 8 weeks", `@keydown.arrow-right.prevent="go(focus + 7)"`,
				`@keydown.arrow-up.prevent="focus % 7 > 0 && go(focus - 1)"`,
				">Mon<", ">Tue<", ">Wed<", ">Thu<", ">Fri<", ">Sat<", ">Sun<",
				`id="wear-grid-month" name="month" value=""`,
				"not worn", "worn twice", "future", "today",
				"Tap a day to see what you wore.",
				`id="wear-grid" class="@container flex flex-col gap-3"`, `class="flex flex-col gap-3 @3xl:flex-row @3xl:items-start @3xl:gap-6"`,
				`<div aria-live="polite">`,
			},
			missing: []string{":class", "querySelector", "lg:flex-row", "Back to recent weeks", `href="/calendar`},
			counts: map[string]int{
				`role="gridcell"`: 84, `role="rowheader"`: 7, `tabindex="0"`: 1, `tabindex="-1"`: 83,
				`aria-current="date"`: 1, "hidden md:block": 4, "group hidden size-8 shrink-0 md:block": 4 * 7, `aria-pressed="true"`: 0,
				`<button type="button" role="gridcell"`: 0, "autofocus": 0, `id="wear-month-2026-03"`: 1,
			},
			match: []string{
				`aria-label="Sat 26 Dec, not worn, today"[^>]*tabindex="0"`, `x-ref="c82"[^>]*aria-label="Sat 26 Dec`,
				`<div role="gridcell" aria-selected="false" :aria-selected="[^"]*" class="[^"]*"><button type="button" x-ref="c0"`,
			},
		},
		{
			name: "cells are labelled and filled by wear and tapping a worn day fills the detail",
			in: components.WearGridInput{ItemID: itemID, Today: sat, Wears: []service.WearEvent{
				{WornOn: gridDay(2026, 12, 24), OutfitName: "Weekday Uniform", WornWith: []service.ItemRef{shirt, jeans}},
				{WornOn: gridDay(2026, 12, 24), WornWith: []service.ItemRef{shirt}},
				{WornOn: gridDay(2026, 12, 22)},
				{WornOn: gridDay(2025, 12, 29)},
			}},
			want: []string{
				`aria-label="Thu 24 Dec, worn twice with Weekday Uniform"`,
				`aria-label="Tue 22 Dec, worn"`,
				`aria-label="Mon 21 Dec, not worn"`,
				`aria-label="Sun 27 Dec, future"`,
				"Thu 24 Dec · Weekday Uniform",
				"Tue 22 Dec · Worn",
				`href="/calendar?date=2026-12-24"`,
				fmt.Sprintf(`href="/items/%s"`, shirt.ID),
				"Open day →",
				`aria-live="polite"`,
				`:aria-selected="(day === &#39;2026-12-24&#39;).toString()"`,
			},
			match: []string{
				`aria-label="Thu 24 Dec, worn twice with Weekday Uniform"[^>]*class="[^"]*\bbg-primary border-2 border-border\b`,
				`aria-label="Tue 22 Dec, worn"[^>]*class="[^"]*\bbg-primary-light border-2 border-border\b`,
				`aria-label="Mon 21 Dec, not worn"[^>]*class="[^"]*\bbg-surface border-2 border-transparent\b`,
				`aria-label="Sun 27 Dec, future"[^>]*class="[^"]*\bborder-2 border-dashed border-border-soft\b`,
				`aria-label="Sat 26 Dec, not worn, today"[^>]*class="[^"]*\bbg-surface border-2 border-transparent outline-2 outline-offset-2 outline-today group-aria-selected:-outline-offset-2\b`,
				`class="[^"]*group-aria-selected:ring-3[^"]*"`,
			},
			counts: map[string]int{fmt.Sprintf(`href="/items/%s"`, shirt.ID): 1, fmt.Sprintf(`href="/items/%s"`, jeans.ID): 1},
		},
		{
			name: "month mode loads that month, offers the way back and presses its month",
			in:   components.WearGridInput{ItemID: itemID, Today: sat, Month: gridDay(2026, 3, 1)},
			want: []string{
				"March 2026", `value="2026-03"`, "Back to recent weeks",
				fmt.Sprintf(`hx-get="/items/%s/wears?month=2026-03"`, itemID),
				fmt.Sprintf(`hx-push-url="/items/%s?tab=history&amp;month=2026-03"`, itemID),
				fmt.Sprintf(`hx-push-url="/items/%s?tab=history"`, itemID),
				`hx-select="#wear-grid" hx-target="#wear-grid" hx-swap="outerHTML"`,
				`aria-label="Sun 1 Mar, not worn"`,
			},
			missing: []string{"Last 12 weeks", "hidden md:block", `aria-current="date"`},
			counts:  map[string]int{`aria-pressed="true"`: 1, `role="gridcell"`: 42, `tabindex="0"`: 1, `x-ref="c`: 31, "autofocus": 0},
			match: []string{
				`aria-pressed="true"[^>]*>\s*<span[^>]*>Mar</span>`, `aria-label="Sun 1 Mar, not worn"[^>]*tabindex="0"`,
				`id="wear-month-2026-03"[^>]*aria-pressed="true"`,
				fmt.Sprintf(`hx-get="/items/%s/wears\?focus=grid"`, itemID),
			},
		},
		{
			name:   "autofocus lands on the grid's tab stop after going back to recent weeks",
			in:     components.WearGridInput{ItemID: itemID, Today: sat, Autofocus: true},
			counts: map[string]int{"autofocus": 1},
			match:  []string{`aria-label="Sat 26 Dec, not worn, today"[^>]*tabindex="0"[^>]*autofocus`},
		},
		{
			name: "today worn gets an outline outside the cell so it shows against either theme's page",
			in:   components.WearGridInput{ItemID: itemID, Today: sat, Wears: []service.WearEvent{{WornOn: sat}}},
			match: []string{
				`aria-label="Sat 26 Dec, worn, today"[^>]*class="[^"]*\bbg-primary-light border-2 border-border outline-2 outline-offset-2 outline-today group-aria-selected:-outline-offset-2\b`,
				`rounded bg-surface outline-2 outline-offset-1 outline-today"></span> today`,
			},
			missing: []string{"border-3", "border-ink"},
			counts:  map[string]int{"outline-today": 2},
		},
		{
			name: "months show a bar sized to the busiest month, future months are disabled",
			in: components.WearGridInput{ItemID: itemID, Today: gridDay(2026, 6, 10), Wears: []service.WearEvent{
				{WornOn: gridDay(2026, 2, 2)}, {WornOn: gridDay(2026, 2, 3)}, {WornOn: gridDay(2026, 2, 4)}, {WornOn: gridDay(2026, 2, 5)},
				{WornOn: gridDay(2026, 4, 1)},
			}},
			want:   []string{"2026 by month", `aria-label="February, 4 wears"`, `aria-label="April, 1 wear"`, `aria-label="January, no wears"`},
			counts: map[string]int{" disabled>": 6, "w-full": 1, "w-3/12": 1},
		},
		{
			name:   "caption leads the grid when there is a pattern",
			in:     components.WearGridInput{ItemID: itemID, Today: sat, Wears: []service.WearEvent{{WornOn: gridDay(2026, 12, 21)}, {WornOn: gridDay(2026, 12, 14)}}},
			want:   []string{"2-week streak"},
			counts: map[string]int{"Mostly": 0},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.WearGrid(tt.in).Render(t.Context(), &buf))
			html := buf.String()

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			for _, re := range tt.match {
				assert.Regexp(t, re, html)
			}
			for s, n := range tt.counts {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
		})
	}
}

func gridDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func weekdays(start time.Time, n int) []time.Time {
	dates := make([]time.Time, n)
	for i := range n {
		dates[i] = start.AddDate(0, 0, 7*i)
	}
	return dates
}
