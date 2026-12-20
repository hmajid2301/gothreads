package components_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitWearWeeks(t *testing.T) {
	t.Parallel()

	wed := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		in    components.WearCalendarInput
		check func(t *testing.T, weeks [][]components.WearCell)
	}{
		{
			name: "52 weeks ending in the current week, Monday first",
			in:   components.WearCalendarInput{Today: wed, Weeks: 52},
			check: func(t *testing.T, weeks [][]components.WearCell) {
				t.Helper()
				require.Len(t, weeks, 52)
				last := weeks[51]
				require.Len(t, last, 7)
				assert.Equal(t, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), last[0].Day)
				assert.False(t, last[2].Future)
				assert.True(t, last[3].Future)
				assert.True(t, last[6].Future)
				assert.Equal(t, time.Date(2025, 12, 22, 0, 0, 0, 0, time.UTC), weeks[0][0].Day)
			},
		},
		{
			name: "counts repeat wears on the same day and ignores dates outside the window",
			in: components.WearCalendarInput{Today: wed, Weeks: 2, Dates: []time.Time{
				time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			}},
			check: func(t *testing.T, weeks [][]components.WearCell) {
				t.Helper()
				assert.Equal(t, 2, weeks[1][1].Count)
				assert.Equal(t, 1, weeks[0][1].Count)
				total := 0
				for _, w := range weeks {
					for _, c := range w {
						total += c.Count
					}
				}
				assert.Equal(t, 3, total)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, components.WearWeeks(tt.in))
		})
	}
}

func TestUnitWearCalendar(t *testing.T) {
	t.Parallel()

	wed := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	err := components.WearCalendar(components.WearCalendarInput{
		Today: wed, Weeks: 2,
		Dates: []time.Time{wed, wed, wed.AddDate(0, 0, -1)},
	}).Render(t.Context(), &buf)
	require.NoError(t, err)
	html := buf.String()

	assert.Contains(t, html, `href="/calendar?date=2026-12-16"`)
	assert.Contains(t, html, `title="16 Dec 2026 · worn 2×"`)
	assert.Contains(t, html, `title="15 Dec 2026 · worn 1×"`)
	assert.Equal(t, 1, strings.Count(html, "bg-accent ring-1"))
	assert.Equal(t, 1, strings.Count(html, "bg-primary ring-1"))
	assert.Equal(t, 10, strings.Count(html, "<a "))
}
