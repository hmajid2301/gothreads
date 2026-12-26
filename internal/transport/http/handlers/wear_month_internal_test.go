package handlers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestUnitParseWearMonth(t *testing.T) {
	t.Parallel()

	midYear := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	newYear := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		in     string
		today  time.Time
		want   time.Time
		wantOK bool
	}{
		{name: "january of this year", in: "2026-01", today: midYear, want: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), wantOK: true},
		{name: "the current month", in: "2026-06", today: midYear, want: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), wantOK: true},
		{name: "a future month", in: "2026-07", today: midYear},
		{name: "last year", in: "2025-12", today: midYear},
		{name: "next year", in: "2027-01", today: midYear},
		{name: "malformed", in: "June", today: midYear},
		{name: "empty", in: "", today: midYear},
		{name: "january after new year", in: "2027-01", today: newYear, want: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), wantOK: true},
		{name: "december before new year", in: "2026-12", today: newYear},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := parseWearMonth(tt.in, tt.today)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}
