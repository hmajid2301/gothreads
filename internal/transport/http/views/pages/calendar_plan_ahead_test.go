package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitCalendarPlanAheadModal(t *testing.T) {
	t.Parallel()

	monday := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	selected := monday.AddDate(0, 0, 3)
	view := CalendarView{Anchor: monday, Selected: selected, Today: selected, Grid: WeekGrid(monday)}
	view.Month = CalendarMonthInput{Month: monday, Week: monday, Today: selected}
	view.ComingUp = CalendarComingUpInput{Today: selected}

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
