package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitInsightsPage(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Mint Chinos", Category: "Bottoms", WearCount: 48, Price: gbp(4000)}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Bubblegum Tee", Category: "Tops", WearCount: 41, Price: gbp(1200), Favourite: true}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Overcoat", Category: "Outerwear", WearCount: 4, Price: gbp(22000)}
	dress := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Lilac Dress", Category: "Dresses"}
	office := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Friday office"}
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

	full := service.Insights{
		Range: service.InsightsRange90d, DaysDressed: 68, Wears: 120, ItemsWorn: 3, TotalItems: 4, ClosetInUse: 75,
		Streak: 6, BestStreak: 21, DueCount: 2,
		Stats:     service.WardrobeStats{TotalItems: 4, TotalWears: 93, Spend: []service.CurrencySpend{{Total: service.Money{Minor: 27200, Currency: "GBP"}, Wears: 93}}},
		Spend:     &service.CurrencySpend{Total: service.Money{Minor: 27200, Currency: "GBP"}, Wears: 93},
		AvgOutfit: 1.76,
		MostWornItems: []service.ItemCount{
			{Item: chinos, Wears: 30, LastWorn: day}, {Item: tee, Wears: 25, LastWorn: day},
		},
		MostWornOutfits: []service.OutfitCount{{Outfit: office, Wears: 14, LastWorn: day}},
		BestValue:       &service.ItemCostPerWear{Item: tee, Cost: service.Money{Minor: 29, Currency: "GBP"}},
		Neglected:       &service.Ghost{Item: coat, LastWorn: day.AddDate(0, -5, 0)},
		CostPerWear: []service.CostPerWearRow{
			{ItemCostPerWear: service.ItemCostPerWear{Item: coat, Cost: service.Money{Minor: 5500, Currency: "GBP"}}, WearsToTarget: 216},
			{ItemCostPerWear: service.ItemCostPerWear{Item: chinos, Cost: service.Money{Minor: 83, Currency: "GBP"}}, PaidOff: true},
		},
		Ghosts: []service.Ghost{{Item: dress}, {Item: coat, LastWorn: day.AddDate(0, -5, 0)}},
		Facts: service.Facts{
			HasFavourites: true, FavouriteItemsPct: 25, FavouriteWearsPct: 38,
			HasWeekday: true, BusiestWeekday: time.Friday, TopColour: "navy",
			PairA: &chinos, PairB: &tee, PairCount: 22,
		},
		Categories: []service.CategoryCount{{Category: "Tops", Items: 1, Wears: 25}, {Category: "Bottoms", Items: 1, Wears: 30}},
	}

	tests := []struct {
		name    string
		view    pages.InsightsView
		want    []string
		notWant []string
	}{
		{
			name: "empty wardrobe",
			view: pages.InsightsView{Insights: service.Insights{Range: service.InsightsRange90d}},
			want: []string{
				"<!doctype html>", "Insights",
				"Nothing logged in the last 90 days yet",
				"Add prices and log wears to see cost per wear.",
				"No closet ghosts",
				"Analyse my wardrobe",
				"Add prices to your items",
				"Log wears to see this",
			},
			notWant: []string{"MVP item", "Signature outfit", "Fun facts", "Build an outfit from these"},
		},
		{
			name: "full page",
			view: pages.InsightsView{
				Insights:  full,
				Occasions: []service.OccasionCount{{Occasion: service.Occasion{Name: "Work"}, Count: 32}},
				Analysis:  service.WardrobeAnalysisState{Status: service.WardrobeAnalysisDone, Result: ai.WardrobeAnalysis{Summary: "Solid basics."}},
			},
			want: []string{
				"You got dressed 68 times and reached for 3 of your 4 pieces.",
				"Days dressed", "Avg outfit", ">1.8 <span", "all-time", "2.92", "272.00 GBP spent",
				"6-day streak", "2 due a wash", "2 closet ghosts",
				`href="/insights?range=30d"`, `href="/insights?range=all"`,
				`aria-current="page"`,
				"Closet in use", "75%",
				"MVP item", "Mint Chinos", "Signature outfit", "Friday office",
				"Best value", "0.29", "Most neglected", "Wool Overcoat",
				fmt.Sprintf(`href="/outfits/new?items=%s"`, coat.ID),
				"Most worn items", "30×", "Most worn outfits", "14×",
				"Cost per wear", "216 more wears", "Paid off",
				"Fun facts", "25%", "38%", "Friday", "navy", "worn together 22×",
				"Closet ghosts", "Lilac Dress", "never worn",
				fmt.Sprintf(`href="/outfits/new?items=%s,%s"`, dress.ID, coat.ID),
				"By category", "Wears by occasion", "Work",
				"Solid basics.",
			},
			notWant: []string{"each wear cost you", "Avg cost / wear", ">Wears<", ">Due a wash<"},
		},
		{
			name: "priced but never worn",
			view: pages.InsightsView{Insights: service.Insights{
				Range: service.InsightsRange90d,
				Spend: &service.CurrencySpend{Total: service.Money{Minor: 8500, Currency: "GBP"}},
			}},
			want: []string{"85.00 GBP spent, wear your priced items to see this"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Insights(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, 1, strings.Count(html, `id="wardrobe-analysis"`))
		})
	}
}
