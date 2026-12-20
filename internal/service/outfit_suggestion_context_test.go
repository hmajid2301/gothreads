package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gothreads/internal/service/ai"
)

func TestUnitOutfitSuggestionContext(t *testing.T) {
	date := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name       string
		location   *Location
		wantSeason string
		want       []string
	}{
		{"winter in north", &Location{Latitude: 51}, "winter", []string{"1", "3", "2"}},
		{"summer in south", &Location{Latitude: -34}, "summer", []string{"2", "3", "1"}},
		{"no location", nil, "", []string{"1", "2", "3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			weather := suggestionWeather(WeatherReport{Location: tt.location}, date)
			items := []ai.ItemSummary{{ID: "1", Seasons: []string{"winter"}}, {ID: "2", Seasons: []string{"summer"}}, {ID: "3"}}
			preferSuggestionSeason(items, weather.Season)
			require.Equal(t, tt.wantSeason, weather.Season)
			require.Equal(t, tt.want, []string{items[0].ID, items[1].ID, items[2].ID})
		})
	}
}

func TestUnitSuggestOutfitSavedLookUsesEligibleItemFacts(t *testing.T) {
	candidates := map[string]Item{"a": {Name: "Blue Shirt", Category: "Tops", ImageURL: "/a"}, "b": {Name: "Chinos", Category: "Bottoms"}}
	raw := []ai.SuggestedItem{{ID: "fake", Name: "Novel"}, {ID: "a", Name: "Wrong", Category: "Wrong", ImageURL: "https://unknown.example/img"}, {ID: "a"}, {ID: "b", Reason: "Works"}}
	for _, tt := range []struct {
		name string
		one  bool
		want []ai.SuggestedItem
	}{
		{"full look", false, []ai.SuggestedItem{{ID: "a", Name: "Blue Shirt", Category: "Tops", ImageURL: "/a"}, {ID: "b", Name: "Chinos", Category: "Bottoms", Reason: "Works"}}},
		{"single slot", true, []ai.SuggestedItem{{ID: "a", Name: "Blue Shirt", Category: "Tops", ImageURL: "/a"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, resolveSuggestedItems(raw, suggestionCandidates{Items: candidates, One: tt.one}))
		})
	}
}
