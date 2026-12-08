package pages_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/pages"
)

func TestUnitMonthGrid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		month     time.Time
		wantFirst string
		wantLast  string
		wantDays  int
	}{
		{name: "december 2026 starts tuesday", month: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), wantFirst: "2026-11-30", wantLast: "2027-01-03", wantDays: 35},
		{name: "february 2027 fits four weeks", month: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), wantFirst: "2027-02-01", wantLast: "2027-02-28", wantDays: 28},
		{name: "march 2026 needs six weeks", month: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), wantFirst: "2026-02-23", wantLast: "2026-04-05", wantDays: 42},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := pages.MonthGrid(tt.month)
			assert.Len(t, got, tt.wantDays)
			assert.Equal(t, tt.wantFirst, got[0].Format(time.DateOnly))
			assert.Equal(t, tt.wantLast, got[len(got)-1].Format(time.DateOnly))
			assert.Equal(t, time.Monday, got[0].Weekday())
			assert.Equal(t, time.Sunday, got[len(got)-1].Weekday())
		})
	}
}
