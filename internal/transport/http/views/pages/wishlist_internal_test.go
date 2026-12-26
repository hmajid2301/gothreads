package pages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestUnitCheckedAgo(t *testing.T) {
	t.Parallel()
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

	for _, tt := range []struct {
		name    string
		checked time.Time
		want    string
	}{
		{"earlier today", time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC), "checked today"},
		{"late yesterday", time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC), "checked yesterday"},
		{"two days", time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC), "checked 2 days ago"},
		{"six days", time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC), "checked 6 days ago"},
		{"a week or more", time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), "checked 2 Dec"},
		{"last year", time.Date(2025, 11, 2, 9, 0, 0, 0, time.UTC), "checked 2 Nov 2025"},
		{"clock skew", time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC), "checked today"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := checkedAgo(tt.checked, today, london)

			assert.Equal(t, tt.want, got)
		})
	}
}
