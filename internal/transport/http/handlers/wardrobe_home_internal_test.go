package handlers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
)

func TestUnitWallClock(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 28, 23, 30, 0, 0, time.UTC)
	tests := []struct {
		name string
		zone string
		want time.Time
	}{
		{name: "utc", zone: "UTC", want: now},
		{name: "ahead of utc rolls into the next day", zone: "Asia/Tokyo", want: time.Date(2026, 12, 29, 8, 30, 0, 0, time.UTC)},
		{name: "behind utc", zone: "America/New_York", want: time.Date(2026, 12, 28, 18, 30, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			loc, err := time.LoadLocation(tt.zone)
			require.NoError(t, err)
			ctx := clock.WithLocation(clock.WithNow(t.Context(), now), loc)

			assert.Equal(t, tt.want, wallClock(ctx))
		})
	}
}
