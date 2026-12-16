package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitCurrentSeason(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		month time.Month
		north string
		south string
	}{
		{name: "december", month: time.December, north: service.SeasonWinter, south: service.SeasonSummer},
		{name: "january", month: time.January, north: service.SeasonWinter, south: service.SeasonSummer},
		{name: "february", month: time.February, north: service.SeasonWinter, south: service.SeasonSummer},
		{name: "march", month: time.March, north: service.SeasonSpring, south: service.SeasonAutumn},
		{name: "april", month: time.April, north: service.SeasonSpring, south: service.SeasonAutumn},
		{name: "may", month: time.May, north: service.SeasonSpring, south: service.SeasonAutumn},
		{name: "june", month: time.June, north: service.SeasonSummer, south: service.SeasonWinter},
		{name: "july", month: time.July, north: service.SeasonSummer, south: service.SeasonWinter},
		{name: "august", month: time.August, north: service.SeasonSummer, south: service.SeasonWinter},
		{name: "september", month: time.September, north: service.SeasonAutumn, south: service.SeasonSpring},
		{name: "october", month: time.October, north: service.SeasonAutumn, south: service.SeasonSpring},
		{name: "november", month: time.November, north: service.SeasonAutumn, south: service.SeasonSpring},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			day := time.Date(2026, tt.month, 15, 0, 0, 0, 0, time.UTC)
			assert.Equal(t, tt.north, service.CurrentSeason(day, 51.5))
			assert.Equal(t, tt.south, service.CurrentSeason(day, -33.9))
			assert.Equal(t, tt.north, service.CurrentSeason(day, 0), "equator behaves as northern")
		})
	}
}

func TestUnitNormalizeSeasons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "none stays empty, never nil", in: nil, want: []string{}},
		{name: "keeps calendar order and drops duplicates", in: []string{"winter", "Spring", "winter", " summer "}, want: []string{"spring", "summer", "winter"}},
		{name: "accepts fall as autumn", in: []string{"fall"}, want: []string{"autumn"}},
		{name: "ignores unknown values", in: []string{"monsoon", "", "autumn"}, want: []string{"autumn"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.NormalizeSeasons(tt.in))
		})
	}
}

func TestUnitParseSeason(t *testing.T) {
	t.Parallel()

	got, ok := service.ParseSeason(" Autumn ")
	assert.True(t, ok)
	assert.Equal(t, service.SeasonAutumn, got)
	_, ok = service.ParseSeason("monsoon")
	assert.False(t, ok)
	_, ok = service.ParseSeason("")
	assert.False(t, ok)
}

func TestUnitMatchesSeason(t *testing.T) {
	t.Parallel()

	assert.True(t, service.MatchesSeason([]string{"summer", "winter"}, ""), "no season filter matches everything")
	assert.True(t, service.MatchesSeason(nil, ""), "untagged pieces are listed when no season is chosen")
	assert.True(t, service.MatchesSeason([]string{"summer", "winter"}, service.SeasonWinter))
	assert.False(t, service.MatchesSeason([]string{"summer"}, service.SeasonWinter))
	assert.False(t, service.MatchesSeason(nil, service.SeasonWinter), "untagged is not a season match, but stays manually selectable")
}
