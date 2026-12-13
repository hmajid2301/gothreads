package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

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
