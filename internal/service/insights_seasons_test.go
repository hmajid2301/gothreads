package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitBuildInsightsSeasons(t *testing.T) {
	t.Parallel()

	tee := insightItem("Tee", "Tops", "", 0, nil)
	chinos := insightItem("Chinos", "Bottoms", "", 0, nil)
	coat := insightItem("Coat", "Outerwear", "", 0, nil)
	work := service.Outfit{ID: uuid.Must(uuid.NewV4()), Name: "Work"}
	today := date(2026, time.December, 16)
	jan, apr, jul, oct := date(2026, time.January, 10), date(2026, time.April, 10), date(2026, time.July, 10), date(2026, time.October, 10)

	tests := []struct {
		name  string
		in    service.BuildInsightsInput
		check func(t *testing.T, got service.Insights)
	}{
		{
			name: "ranks items and outfits per season",
			in: service.BuildInsightsInput{
				Today: today, Range: service.InsightsRange90d,
				Items:   []service.Item{tee, chinos},
				Outfits: []service.Outfit{work},
				ItemWears: []service.ItemWear{
					{ItemID: tee.ID, WornOn: jan}, {ItemID: tee.ID, WornOn: jan.AddDate(0, 0, 1)}, {ItemID: chinos.ID, WornOn: jan},
					{ItemID: tee.ID, WornOn: jul},
				},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: jan}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.Len(t, got.SeasonFavourites, 4)
				winter := got.SeasonFavourites[0]
				assert.Equal(t, service.SeasonWinter, winter.Season)
				assert.True(t, winter.Current)
				assert.Equal(t, 2, winter.Days)
				assert.Equal(t, []string{"Tee", "Chinos"}, itemCountNames(winter.Items))
				require.NotNil(t, winter.Outfit)
				assert.Equal(t, "Work", winter.Outfit.Outfit.Name)
				summer := got.SeasonFavourites[2]
				assert.Equal(t, service.SeasonSummer, summer.Season)
				assert.False(t, summer.Current)
				assert.Equal(t, []string{"Tee"}, itemCountNames(summer.Items))
				assert.Nil(t, summer.Outfit)
			},
		},
		{
			name: "empty seasons and no year-round core",
			in: service.BuildInsightsInput{
				Today: today, Range: service.InsightsRange90d,
				Items:     []service.Item{tee},
				ItemWears: []service.ItemWear{{ItemID: tee.ID, WornOn: jan}, {ItemID: tee.ID, WornOn: apr}, {ItemID: tee.ID, WornOn: jul}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				autumn := got.SeasonFavourites[3]
				assert.Equal(t, service.SeasonAutumn, autumn.Season)
				assert.Zero(t, autumn.Days)
				assert.Empty(t, autumn.Items)
				assert.Empty(t, got.YearRoundCore)
			},
		},
		{
			name: "year-round core needs every season",
			in: service.BuildInsightsInput{
				Today: today, Range: service.InsightsRange30d,
				Items: []service.Item{tee, chinos, coat},
				ItemWears: []service.ItemWear{
					{ItemID: tee.ID, WornOn: jan}, {ItemID: tee.ID, WornOn: apr}, {ItemID: tee.ID, WornOn: jul}, {ItemID: tee.ID, WornOn: oct},
					{ItemID: chinos.ID, WornOn: jan}, {ItemID: chinos.ID, WornOn: apr}, {ItemID: chinos.ID, WornOn: jul},
					{ItemID: coat.ID, WornOn: oct},
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, []string{"Tee"}, itemNames(got.YearRoundCore))
			},
		},
		{
			name: "seasons ignore the selected range and archived items",
			in: service.BuildInsightsInput{
				Today: today, Range: service.InsightsRange30d,
				Items:     []service.Item{tee, archivedItem(chinos)},
				ItemWears: []service.ItemWear{{ItemID: tee.ID, WornOn: jul}, {ItemID: chinos.ID, WornOn: jul}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, []string{"Tee"}, itemCountNames(got.SeasonFavourites[2].Items))
				assert.Zero(t, got.Wears)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildInsights(tt.in))
		})
	}
}

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func archivedItem(item service.Item) service.Item {
	item.Archived = true
	return item
}

func itemCountNames(rows []service.ItemCount) []string {
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Item.Name)
	}
	return names
}

func itemNames(items []service.Item) []string {
	names := make([]string, 0, len(items))
	for _, i := range items {
		names = append(names, i.Name)
	}
	return names
}
