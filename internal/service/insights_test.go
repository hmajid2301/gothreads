package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitParseInsightsRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want service.InsightsRange
	}{
		{in: "", want: service.InsightsRange90d},
		{in: "bogus", want: service.InsightsRange90d},
		{in: "30d", want: service.InsightsRange30d},
		{in: "year", want: service.InsightsRangeYear},
		{in: "all", want: service.InsightsRangeAll},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.ParseInsightsRange(tt.in))
		})
	}
}

func TestUnitInsightsRangeSince(t *testing.T) {
	t.Parallel()

	today := day(0)
	tests := []struct {
		r    service.InsightsRange
		want time.Time
	}{
		{r: service.InsightsRange30d, want: day(-29)},
		{r: service.InsightsRange90d, want: day(-89)},
		{r: service.InsightsRangeYear, want: day(-364)},
		{r: service.InsightsRangeAll, want: time.Time{}},
	}
	for _, tt := range tests {
		t.Run(string(tt.r), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.r.Since(today))
		})
	}
}

func TestUnitInsightsRangeDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		r    service.InsightsRange
		want int
	}{
		{r: service.InsightsRange30d, want: 30},
		{r: service.InsightsRange90d, want: 90},
		{r: service.InsightsRangeYear, want: 365},
		{r: service.InsightsRangeAll, want: 0},
	}
	for _, tt := range tests {
		t.Run(string(tt.r), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.r.Days())
		})
	}
}

func TestUnitBuildInsights(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	chinos := insightItem("Chinos", "Bottoms", "navy", 48, gbp(4000))
	tee := insightItem("Tee", "Tops", "pink", 41, gbp(1200))
	coat := insightItem("Coat", "Outerwear", "grey", 4, gbp(22000))
	dress := insightItem("Dress", "Dresses", "", 0, gbp(8500))
	shirt := insightItem("Shirt", "Tops", "", 0, nil)
	archived := insightItem("Old", "Tops", "red", 9, gbp(100))
	archived.Archived = true
	work := service.Outfit{ID: uuid.Must(uuid.NewV4()), Name: "Work"}
	brunch := service.Outfit{ID: uuid.Must(uuid.NewV4()), Name: "Brunch"}

	tests := []struct {
		name  string
		in    service.BuildInsightsInput
		check func(t *testing.T, got service.Insights)
	}{
		{
			name: "empty",
			in:   service.BuildInsightsInput{Today: day(0), Range: service.InsightsRange90d},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Zero(t, got.DaysDressed)
				assert.Zero(t, got.ClosetInUse)
				assert.Empty(t, got.MostWornItems)
				assert.Nil(t, got.BestValue)
				assert.Nil(t, got.Neglected)
				assert.False(t, got.Facts.HasFavourites)
				assert.False(t, got.Facts.HasWeekday)
				assert.Nil(t, got.Facts.PairA)
				assert.Zero(t, got.AvgOutfit)
				assert.Nil(t, got.Spend)
			},
		},
		{
			name: "all time has a zero since",
			in:   service.BuildInsightsInput{Today: day(0), Range: service.InsightsRangeAll},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.True(t, got.Since.IsZero())
			},
		},
		{
			name: "avg outfit ignores outfit-only days",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:       []service.Item{chinos, tee},
				Outfits:     []service.Outfit{work},
				ItemWears:   []service.ItemWear{wear(chinos, -1), wear(tee, -1), wear(chinos, -2), wear(tee, -2), wear(tee, -3)},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: day(-4)}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.InDelta(t, 5.0/3.0, got.AvgOutfit, 0.001)
			},
		},
		{
			name: "spend uses the most common currency",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{chinos, tee, insightItem("Euro", "Tops", "", 3, &service.Money{Minor: 900, Currency: "EUR"})},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.Spend)
				assert.Equal(t, service.Money{Minor: 5200, Currency: "GBP"}, got.Spend.Total)
				assert.Equal(t, 89, got.Spend.Wears)
			},
		},
		{
			name: "spend ignores unworn currencies like best value",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{
					tee,
					insightItem("E1", "Tops", "", 0, &service.Money{Minor: 900, Currency: "EUR"}),
					insightItem("E2", "Tops", "", 0, &service.Money{Minor: 900, Currency: "EUR"}),
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.Spend)
				assert.Equal(t, "GBP", got.Spend.Total.Currency)
				assert.Equal(t, got.BestValue.Cost.Currency, got.Spend.Total.Currency)
			},
		},
		{
			name: "spend currency tie goes alphabetical",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{tee, insightItem("Euro", "Tops", "", 3, &service.Money{Minor: 900, Currency: "EUR"})},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.Spend)
				assert.Equal(t, "EUR", got.Spend.Total.Currency)
			},
		},
		{
			name: "basic counts within range",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items: []service.Item{chinos, tee, shirt},
				ItemWears: []service.ItemWear{
					wear(chinos, -1), wear(chinos, -2), wear(tee, -2), wear(tee, -5), wear(chinos, -5),
					wear(shirt, -40),
				},
				LastWorn: map[uuid.UUID]time.Time{chinos.ID: day(-1), tee.ID: day(-2), shirt.ID: day(-40)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 3, got.DaysDressed)
				assert.Equal(t, 5, got.Wears)
				assert.Equal(t, 2, got.ItemsWorn)
				assert.Equal(t, 3, got.TotalItems)
				assert.Equal(t, 66, got.ClosetInUse)
				assert.Equal(t, day(-29), got.Since)
				assert.InDelta(t, 5.0/3.0, got.AvgOutfit, 0.001)
				require.Len(t, got.MostWornItems, 2)
				assert.Equal(t, "Chinos", got.MostWornItems[0].Item.Name)
				assert.Equal(t, 3, got.MostWornItems[0].Wears)
				assert.Equal(t, day(-1), got.MostWornItems[0].LastWorn)
				require.Len(t, got.Ghosts, 1)
				assert.Equal(t, "Shirt", got.Ghosts[0].Item.Name)
				assert.Equal(t, day(-40), got.Ghosts[0].LastWorn)
			},
		},
		{
			name: "streak counts back from today",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d, Items: []service.Item{tee},
				ItemWears:   []service.ItemWear{wear(tee, 0), wear(tee, -1), wear(tee, -4), wear(tee, -5), wear(tee, -6), wear(tee, -7)},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: day(-2)}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 3, got.Streak)
				assert.Equal(t, 4, got.BestStreak)
			},
		},
		{
			name: "streak runs past the start of the range",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d, Items: []service.Item{tee},
				ItemWears: everyDay(tee, 45),
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 30, got.DaysDressed)
				assert.Equal(t, 45, got.Streak)
				assert.Equal(t, 45, got.BestStreak)
			},
		},
		{
			name: "streak still counts from yesterday when today is empty",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d, Items: []service.Item{tee},
				ItemWears: []service.ItemWear{wear(tee, -1), wear(tee, -2)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 2, got.Streak)
			},
		},
		{
			name: "duplicate day counts two wears but one day",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d, Items: []service.Item{tee},
				ItemWears: []service.ItemWear{wear(tee, 0), wear(tee, 0)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 2, got.Wears)
				assert.Equal(t, 1, got.DaysDressed)
				assert.Equal(t, 1, got.Streak)
			},
		},
		{
			name: "archived items ignored",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items:     []service.Item{tee, archived},
				ItemWears: []service.ItemWear{wear(archived, -1), wear(archived, -2)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 1, got.TotalItems)
				assert.Zero(t, got.Wears)
				assert.Empty(t, got.MostWornItems)
				require.Len(t, got.Ghosts, 1)
				assert.Equal(t, "Tee", got.Ghosts[0].Item.Name)
				for _, row := range got.CostPerWear {
					assert.NotEqual(t, "Old", row.Item.Name)
				}
			},
		},
		{
			name: "cost per wear target, best value and neglected",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{chinos, tee, coat, dress, shirt},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.Len(t, got.CostPerWear, 3)
				assert.Equal(t, "Coat", got.CostPerWear[0].Item.Name)
				assert.Equal(t, 216, got.CostPerWear[0].WearsToTarget)
				assert.False(t, got.CostPerWear[0].PaidOff)
				assert.Equal(t, "Chinos", got.CostPerWear[1].Item.Name)
				assert.True(t, got.CostPerWear[1].PaidOff)
				require.NotNil(t, got.BestValue)
				assert.Equal(t, "Tee", got.BestValue.Item.Name)
				require.NotNil(t, got.Neglected)
				assert.Equal(t, "Chinos", got.Neglected.Item.Name, "all never worn in range: first priced ghost wins")
			},
		},
		{
			name: "cost per wear rows come from net cost",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{
					withRepairCost(coat, 5000),
					withSale(insightItem("Flipped", "Tops", "", 2, gbp(3000)), 4500),
					withRepairCost(insightItem("Cheap tee", "Tops", "", 10, gbp(500)), 1000),
					insightItem("Basic tee", "Tops", "", 10, gbp(1000)),
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.Len(t, got.CostPerWear, 4)
				assert.Equal(t, "Coat", got.CostPerWear[0].Item.Name)
				assert.Equal(t, service.Money{Minor: 27000, Currency: "GBP"}, got.CostPerWear[0].Net.Net)
				assert.Equal(t, 266, got.CostPerWear[0].WearsToTarget)
				assert.Equal(t, "Cheap tee", got.CostPerWear[1].Item.Name)
				assert.Equal(t, 5, got.CostPerWear[1].WearsToTarget)
				last := got.CostPerWear[3]
				assert.Equal(t, "Flipped", last.Item.Name)
				assert.True(t, last.Net.Profit())
				assert.True(t, last.PaidOff, "a profit item is paid off")
				assert.Zero(t, last.WearsToTarget)
				require.NotNil(t, got.BestValue)
				assert.Equal(t, "Flipped", got.BestValue.Item.Name)
			},
		},
		{
			name: "best value picks by net, not price",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{
					withRepairCost(insightItem("Cheap tee", "Tops", "", 10, gbp(500)), 1000),
					insightItem("Basic tee", "Tops", "", 10, gbp(1000)),
					insightItem("Euro tee", "Tops", "", 100, &service.Money{Minor: 100, Currency: "EUR"}),
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.BestValue)
				assert.Equal(t, "Basic tee", got.BestValue.Item.Name)
				assert.Equal(t, service.Money{Minor: 100, Currency: "GBP"}, got.BestValue.Cost)
			},
		},
		{
			name: "money counts archived items, repairs and sales in the dominant currency",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{withRepairCost(tee, 800)},
				ArchivedItems: []service.Item{
					withSale(insightItem("Sold coat", "Outerwear", "", 6, gbp(9000)), 3000),
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.Spend)
				assert.Equal(t, service.Money{Minor: 2000, Currency: "GBP"}, got.Spend.Total)
				require.NotNil(t, got.Money)
				assert.Equal(t, service.Money{Minor: 11000, Currency: "GBP"}, got.Money.Spent)
				assert.Equal(t, service.Money{Minor: 3000, Currency: "GBP"}, got.Money.Recovered)
				for _, row := range got.CostPerWear {
					assert.NotEqual(t, "Sold coat", row.Item.Name)
				}
			},
		},
		{
			name: "best value stays in the most common currency",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{
					chinos, coat,
					insightItem("Cheap", "Tops", "", 100, &service.Money{Minor: 100, Currency: "EUR"}),
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.BestValue)
				assert.Equal(t, "Chinos", got.BestValue.Item.Name)
			},
		},
		{
			name: "outfits ranked by worn days in range",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Outfits: []service.Outfit{work, brunch},
				OutfitWears: []service.OutfitWear{
					{OutfitID: work.ID, WornOn: day(-1)},
					{OutfitID: brunch.ID, WornOn: day(-2)},
					{OutfitID: brunch.ID, WornOn: day(-3)},
					{OutfitID: work.ID, WornOn: day(-60)},
					{OutfitID: work.ID, WornOn: day(-61)},
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.Len(t, got.MostWornOutfits, 2)
				assert.Equal(t, "Brunch", got.MostWornOutfits[0].Outfit.Name)
				assert.Equal(t, 2, got.MostWornOutfits[0].Wears)
				assert.Equal(t, 3, got.DaysDressed)
			},
		},
		{
			name: "fun facts",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange90d,
				Items: []service.Item{favourite(chinos), tee, coat, shirt},
				ItemWears: []service.ItemWear{
					wear(chinos, -7), wear(tee, -7), wear(chinos, -14), wear(tee, -14), wear(coat, -14),
					wear(chinos, -1),
				},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.True(t, got.Facts.HasFavourites)
				assert.Equal(t, 25, got.Facts.FavouriteItemsPct)
				assert.Equal(t, 50, got.Facts.FavouriteWearsPct)
				assert.True(t, got.Facts.HasWeekday)
				assert.Equal(t, day(-7).Weekday(), got.Facts.BusiestWeekday)
				assert.Equal(t, "Navy", got.Facts.TopColour)
				require.NotNil(t, got.Facts.PairA)
				require.NotNil(t, got.Facts.PairB)
				assert.ElementsMatch(t, []string{"Chinos", "Tee"}, []string{got.Facts.PairA.Name, got.Facts.PairB.Name})
				assert.Equal(t, 2, got.Facts.PairCount)
			},
		},
		{
			name: "ghosts list never worn first, then longest unworn",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:     []service.Item{tee, coat, dress},
				ItemWears: []service.ItemWear{wear(tee, -40), wear(coat, -200)},
				LastWorn:  map[uuid.UUID]time.Time{tee.ID: day(-40), coat.ID: day(-200)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.Len(t, got.Ghosts, 3)
				assert.Equal(t, "Dress", got.Ghosts[0].Item.Name)
				assert.True(t, got.Ghosts[0].LastWorn.IsZero())
				assert.Equal(t, "Coat", got.Ghosts[1].Item.Name)
				assert.Equal(t, "Tee", got.Ghosts[2].Item.Name)
			},
		},
		{
			name: "most neglected is the priced item unworn longest, never worn first",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:     []service.Item{tee, coat, dress, shirt},
				ItemWears: []service.ItemWear{wear(tee, -40), wear(coat, -200)},
				LastWorn:  map[uuid.UUID]time.Time{tee.ID: day(-40), coat.ID: day(-200)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.Neglected)
				assert.Equal(t, "Dress", got.Neglected.Item.Name)
			},
		},
		{
			name: "most neglected skips unpriced and prefers the oldest wear",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:     []service.Item{tee, coat, shirt},
				ItemWears: []service.ItemWear{wear(tee, -200), wear(coat, -40)},
				LastWorn:  map[uuid.UUID]time.Time{tee.ID: day(-200), coat.ID: day(-40)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				require.NotNil(t, got.Neglected)
				assert.Equal(t, "Tee", got.Neglected.Item.Name)
			},
		},
		{
			name: "categories use wears in range",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:     []service.Item{tee, shirt, chinos},
				ItemWears: []service.ItemWear{wear(tee, -1), wear(shirt, -2), wear(chinos, -100)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, []service.CategoryCount{
					{Category: "Bottoms", Items: 1, ItemsWorn: 0, Wears: 0},
					{Category: "Tops", Items: 2, ItemsWorn: 2, Wears: 2},
				}, got.Categories)
			},
		},
		{
			name: "categories sort by share of pieces worn",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:     []service.Item{tee, shirt, chinos, dress},
				ItemWears: []service.ItemWear{wear(tee, -1), wear(chinos, -2)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, []service.CategoryCount{
					{Category: "Dresses", Items: 1, ItemsWorn: 0, Wears: 0},
					{Category: "Tops", Items: 2, ItemsWorn: 1, Wears: 1},
					{Category: "Bottoms", Items: 1, ItemsWorn: 1, Wears: 1},
				}, got.Categories)
			},
		},
		{
			name: "previous period summary",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:       []service.Item{tee, chinos},
				Outfits:     []service.Outfit{work},
				ItemWears:   []service.ItemWear{wear(tee, -1), wear(chinos, -2), wear(tee, -3), wear(tee, -35)},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: day(-40)}, {OutfitID: work.ID, WornOn: day(-90)}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 30, got.RangeDays)
				assert.Equal(t, &service.PeriodSummary{DaysDressed: 2, ClosetInUse: 50}, got.Previous)
			},
		},
		{
			name: "no previous wears leaves previous nil",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items: []service.Item{tee}, ItemWears: []service.ItemWear{wear(tee, -1)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Nil(t, got.Previous)
			},
		},
		{
			name: "all time has no previous period",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRangeAll,
				Items: []service.Item{tee}, ItemWears: []service.ItemWear{wear(tee, -1), wear(tee, -500)},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Nil(t, got.Previous)
				assert.Zero(t, got.RangeDays)
				assert.Len(t, got.Weekly, 52)
			},
		},
		{
			name: "weekly buckets end today",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:       []service.Item{tee, chinos},
				Outfits:     []service.Outfit{work},
				ItemWears:   []service.ItemWear{wear(tee, 0), wear(chinos, 0), wear(tee, -1), wear(tee, -8), wear(tee, -32)},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: day(-29)}},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, []int{1, 0, 0, 1, 2}, got.Weekly)
			},
		},
		{
			name: "saved outfit share, overdue item and never worn count",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items: []service.Item{
					tee, dress,
					withLaundry(chinos, 2, 5), withLaundry(coat, 2, 3),
				},
				Outfits:     []service.Outfit{work},
				ItemWears:   []service.ItemWear{wear(tee, -1), wear(tee, -2), wear(chinos, -3), wear(coat, -4)},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: day(-1)}},
				LastWorn:    map[uuid.UUID]time.Time{},
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, 25, got.SavedOutfitPct)
				require.NotNil(t, got.MostOverdue)
				assert.Equal(t, "Chinos", got.MostOverdue.Name)
				assert.Equal(t, 1, got.NeverWorn)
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

func day(offset int) time.Time {
	return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
}

func TestUnitBuildInsightsSwatches(t *testing.T) {
	t.Parallel()

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV4()), Name: "A", Color: "navy"},
		{ID: uuid.Must(uuid.NewV4()), Name: "B", Color: "pink"},
		{ID: uuid.Must(uuid.NewV4()), Name: "C", Color: "pink"},
		{ID: uuid.Must(uuid.NewV4()), Name: "D", Color: "grey"},
		{ID: uuid.Must(uuid.NewV4()), Name: "E", ColorSwatch: "Black"},
		{ID: uuid.Must(uuid.NewV4()), Name: "F"},
	}

	got := service.BuildInsights(service.BuildInsightsInput{Today: day(0), Range: service.InsightsRangeAll, Items: items})

	assert.Equal(t, []service.SwatchCount{
		{Swatch: "Pink", Items: 2},
		{Swatch: "Black", Items: 1},
		{Swatch: "Grey", Items: 1},
		{Swatch: "Navy", Items: 1},
	}, got.Swatches)
}

func insightItem(name, category, colour string, wears int, price *service.Money) service.Item {
	return service.Item{ID: uuid.Must(uuid.NewV4()), Name: name, Category: category, Color: colour, WearCount: wears, Price: price}
}

func favourite(item service.Item) service.Item {
	item.Favourite = true
	return item
}

func withLaundry(item service.Item, threshold, sinceWash int) service.Item {
	item.Laundry = service.Laundry{Threshold: threshold, WearsSinceWash: sinceWash}
	return item
}

func everyDay(item service.Item, days int) []service.ItemWear {
	out := make([]service.ItemWear, days)
	for i := range out {
		out[i] = wear(item, -i)
	}
	return out
}

func wear(item service.Item, offset int) service.ItemWear {
	return service.ItemWear{ItemID: item.ID, WornOn: day(offset)}
}

func TestUnitInsightsServicePage(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	now := func() time.Time { return today.Add(15 * time.Hour) }
	tee := insightItem("Tee", "Tops", "pink", 3, nil)
	gone := insightItem("Old coat", "Outerwear", "grey", 0, nil)
	leftOn := today.AddDate(0, 0, -3)
	gone.Archived, gone.Archive.LeftOn = true, &leftOn
	dbErr := errors.New("db down")

	tests := []struct {
		name    string
		setup   func(m insightsPageMocks)
		zone    string
		wantErr string
		check   func(t *testing.T, got service.Insights)
	}{
		{
			name: "range ends on today in the user's zone",
			zone: "Pacific/Kiritimati",
			setup: func(m insightsPageMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item(nil)).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.store.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, service.InsightsRange30d.Since(today.AddDate(0, 0, 1)), got.Since)
			},
		},
		{
			name: "loads all-time wears and filters to the range",
			setup: func(m insightsPageMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return([]service.Item{gone}, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return([]service.Item{withRepairCost(tee, 900)}, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{gone}).Return([]service.Item{withRepairCost(gone, 1100)}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return([]service.ItemWear{{ItemID: tee.ID, WornOn: today}, {ItemID: tee.ID, WornOn: today.AddDate(0, 0, -40)}}, nil)
				m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.store.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{tee.ID: today}, nil)
			},
			check: func(t *testing.T, got service.Insights) {
				t.Helper()
				assert.Equal(t, service.InsightsRange30d, got.Range)
				assert.Equal(t, 1, got.Wears)
				assert.Equal(t, 1, got.Streak)
				require.NotNil(t, got.Previous)
				assert.Equal(t, 1, got.Previous.DaysDressed)
				require.NotNil(t, got.Leaving)
				assert.Equal(t, 1, got.Leaving.Count)
				assert.Equal(t, []service.CurrencyMoney{{
					Currency: "GBP", Spent: service.Money{Minor: 2000, Currency: "GBP"}, Recovered: service.Money{Currency: "GBP"},
				}}, got.Stats.Money, "repair costs on active and archived items are attached")
			},
		},
		{
			name: "item wear error is wrapped",
			setup: func(m insightsPageMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item(nil)).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.store.EXPECT().ListItemWearsSince(mock.Anything, mock.Anything).Return(nil, dbErr)
			},
			wantErr: "failed to list item wears",
		},
		{
			name: "repair cost error is wrapped",
			setup: func(m insightsPageMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return(nil, dbErr)
			},
			wantErr: "failed to attach repair costs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := insightsPageMocks{
				store: mocks.NewMockInsightsStore(t), items: mocks.NewMockItemLister(t), archived: mocks.NewMockInsightsArchived(t),
				outfits: mocks.NewMockInsightsOutfits(t), costs: mocks.NewMockRepairCostAttacher(t),
			}
			tt.setup(m)
			svc := service.NewInsightsService(service.NewInsightsServiceInput{Store: m.store, Items: m.items, Archived: m.archived, Outfits: m.outfits, Costs: m.costs, Now: now})

			ctx := t.Context()
			if tt.zone != "" {
				ctx = clock.WithLocation(ctx, clock.Resolve(tt.zone))
			}

			got, err := svc.Page(ctx, service.InsightsRange30d)

			if tt.wantErr != "" {
				require.ErrorIs(t, err, dbErr)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

func TestUnitInsightsServiceYear(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	now := func() time.Time { return today.Add(10 * time.Hour) }
	owner := uuid.Must(uuid.NewV7())
	tee := insightItem("Tee", "Tops", "pink", 3, &service.Money{Minor: 2000, Currency: "GBP"})
	tee.AcquiredOn = ptr(time.Date(2023, 4, 1, 0, 0, 0, 0, time.UTC))
	gone := insightItem("Old coat", "Outerwear", "grey", 0, nil)
	gone.Archived = true
	dbErr := errors.New("db down")
	wears := []service.ItemWear{
		{ItemID: gone.ID, WornOn: time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)},
		{ItemID: gone.ID, WornOn: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
		{ItemID: tee.ID, WornOn: time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)},
	}
	tripID := uuid.Must(uuid.NewV7())
	loaded := func(m insightsYearMocks) {
		m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil)
		m.archived.EXPECT().ListArchivedItems(mock.Anything).Return([]service.Item{gone}, nil)
		m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return([]service.Item{withRepairCost(tee, 500)}, nil)
		m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{gone}).Return([]service.Item{gone}, nil)
		m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
		m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(wears, nil)
		m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
	}

	tests := []struct {
		name     string
		year     int
		setup    func(m insightsYearMocks)
		wantErr  error
		wantText string
		check    func(t *testing.T, got service.YearReview)
	}{
		{
			name: "builds the year with archived wears, repair costs, trips and their pieces",
			year: 2026,
			setup: func(m insightsYearMocks) {
				loaded(m)
				m.trips.EXPECT().Spans(mock.Anything, owner, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)).
					Return([]service.TripSpan{{ID: tripID, Depart: time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC), Return: time.Date(2026, 6, 3, 0, 0, 0, 0, time.UTC)}}, nil)
				m.trips.EXPECT().PieceFlags(mock.Anything, owner, []uuid.UUID{tripID}).Return([]service.TripPieceFlag{{TripID: tripID, ItemID: tee.ID, Packed: true}}, nil)
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				assert.Equal(t, []int{2024, 2025, 2026}, got.Years)
				assert.True(t, got.SoFar)
				require.NotNil(t, got.Days)
				assert.Equal(t, 2, got.Days.Logged)
				assert.True(t, got.Days.HasTravel)
				require.NotNil(t, got.Road)
				assert.Equal(t, 1, got.Road.CameAlong)
				assert.Equal(t, 0, got.Road.NeverWorn, "worn on 2 Jun, during the trip")
				require.NotNil(t, got.Money)
				assert.Equal(t, service.Money{Minor: 2500, Currency: "GBP"}, got.Money.PerWear, "price plus the repair over one wear")
			},
		},
		{
			name: "a valid year with nothing logged",
			year: 2025,
			setup: func(m insightsYearMocks) {
				loaded(m)
				m.trips.EXPECT().Spans(mock.Anything, owner, mock.Anything, mock.Anything).Return(nil, nil)
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				assert.Equal(t, 2025, got.Year)
				assert.Nil(t, got.Days)
			},
		},
		{name: "before the first wear, even if an item was acquired then", year: 2023, setup: loaded, wantErr: service.ErrNotFound},
		{name: "a future year", year: 2027, setup: loaded, wantErr: service.ErrNotFound},
		{
			name: "item wear error is wrapped",
			year: 2026,
			setup: func(m insightsYearMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item(nil)).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(nil, dbErr)
			},
			wantErr: dbErr, wantText: "failed to list item wears",
		},
		{
			name: "trip error is wrapped",
			year: 2026,
			setup: func(m insightsYearMocks) {
				loaded(m)
				m.trips.EXPECT().Spans(mock.Anything, owner, mock.Anything, mock.Anything).Return(nil, dbErr)
			},
			wantErr: dbErr, wantText: "failed to list trips",
		},
		{
			name: "trip piece error is wrapped",
			year: 2026,
			setup: func(m insightsYearMocks) {
				loaded(m)
				m.trips.EXPECT().Spans(mock.Anything, owner, mock.Anything, mock.Anything).Return([]service.TripSpan{{ID: tripID}}, nil)
				m.trips.EXPECT().PieceFlags(mock.Anything, owner, []uuid.UUID{tripID}).Return(nil, dbErr)
			},
			wantErr: dbErr, wantText: "failed to list trip pieces",
		},
		{
			name: "repair cost error is wrapped",
			year: 2026,
			setup: func(m insightsYearMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return(nil, dbErr)
			},
			wantErr: dbErr, wantText: "failed to attach repair costs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := insightsYearMocks{
				store: mocks.NewMockInsightsStore(t), items: mocks.NewMockItemLister(t), archived: mocks.NewMockInsightsArchived(t),
				outfits: mocks.NewMockInsightsOutfits(t), trips: mocks.NewMockInsightsTrips(t), costs: mocks.NewMockRepairCostAttacher(t),
			}
			tt.setup(m)
			svc := service.NewInsightsService(service.NewInsightsServiceInput{
				Store: m.store, Items: m.items, Archived: m.archived, Outfits: m.outfits, Trips: m.trips, Costs: m.costs, Now: now,
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})

			got, err := svc.Year(ctx, tt.year)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Contains(t, err.Error(), tt.wantText)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

type insightsYearMocks struct {
	store    *mocks.MockInsightsStore
	items    *mocks.MockItemLister
	archived *mocks.MockInsightsArchived
	outfits  *mocks.MockInsightsOutfits
	trips    *mocks.MockInsightsTrips
	costs    *mocks.MockRepairCostAttacher
}

type insightsPageMocks struct {
	store    *mocks.MockInsightsStore
	items    *mocks.MockItemLister
	archived *mocks.MockInsightsArchived
	outfits  *mocks.MockInsightsOutfits
	costs    *mocks.MockRepairCostAttacher
}

func withRepairCost(item service.Item, minor int64) service.Item {
	item.RepairCosts = []service.RepairCost{{Total: service.Money{Minor: minor, Currency: "GBP"}, Repairs: 1}}
	return item
}

func withSale(item service.Item, minor int64) service.Item {
	item.Archive = service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: minor, Currency: "GBP"}}
	return item
}
