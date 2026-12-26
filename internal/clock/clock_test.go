package clock_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/clock"
)

func TestUnitResolve(t *testing.T) {
	tests := []struct {
		name       string
		locationTZ string
		cookieTZ   string
		want       string
	}{
		{name: "location timezone wins over cookie", locationTZ: "Pacific/Auckland", cookieTZ: "America/Los_Angeles", want: "Pacific/Auckland"},
		{name: "cookie used without location timezone", cookieTZ: "America/Los_Angeles", want: "America/Los_Angeles"},
		{name: "invalid location timezone falls back to cookie", locationTZ: "Mars/Olympus", cookieTZ: "Europe/London", want: "Europe/London"},
		{name: "invalid cookie is UTC", cookieTZ: "not/a-zone", want: "UTC"},
		{name: "path traversal cookie is UTC", cookieTZ: "../../etc/passwd", want: "UTC"},
		{name: "Local is never trusted", cookieTZ: "Local", want: "UTC"},
		{name: "nothing is UTC", want: "UTC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := clock.Resolve(tt.locationTZ, tt.cookieTZ)

			assert.Equal(t, tt.want, got.String())
		})
	}
}

func TestUnitTodayAt(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		zone string
		want time.Time
	}{
		{name: "auckland is already tomorrow", now: time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC), zone: "Pacific/Auckland", want: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
		{name: "los angeles is still yesterday", now: time.Date(2026, 12, 25, 0, 30, 0, 0, time.UTC), zone: "America/Los_Angeles", want: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)},
		{name: "utc is the utc day", now: time.Date(2026, 12, 25, 23, 59, 0, 0, time.UTC), zone: "UTC", want: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := clock.TodayAt(tt.now, clock.Resolve(tt.zone, ""))

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitLocationFromContext(t *testing.T) {
	tests := []struct {
		name string
		zone *time.Location
		want string
	}{
		{name: "no zone in context is UTC", want: "UTC"},
		{name: "zone in context", zone: clock.Resolve("Pacific/Auckland", ""), want: "Pacific/Auckland"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			if tt.zone != nil {
				ctx = clock.WithLocation(ctx, tt.zone)
			}

			assert.Equal(t, tt.want, clock.Location(ctx).String())
		})
	}
}

func TestUnitTodayWithNow(t *testing.T) {
	now := time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC)

	tests := []struct {
		name string
		zone *time.Location
		want time.Time
	}{
		{name: "pinned now in UTC", want: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)},
		{name: "pinned now in a zone ahead of UTC", zone: clock.Resolve("Europe/Berlin"), want: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := clock.WithNow(t.Context(), now)
			if tt.zone != nil {
				ctx = clock.WithLocation(ctx, tt.zone)
			}

			assert.Equal(t, tt.want, clock.Today(ctx))
		})
	}
}

func TestUnitWithResolver(t *testing.T) {
	calls := 0
	ctx := clock.WithResolver(t.Context(), func() *time.Location {
		calls++
		return clock.Resolve("Asia/Tokyo", "")
	})

	assert.Equal(t, 0, calls)

	assert.Equal(t, "Asia/Tokyo", clock.Location(ctx).String())
	assert.Equal(t, "Asia/Tokyo", clock.Location(ctx).String())
	assert.Equal(t, 1, calls)
}
