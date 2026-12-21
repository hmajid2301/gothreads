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
		Range: service.InsightsRange90d, RangeDays: 90, DaysDressed: 68, Wears: 120, ItemsWorn: 3, TotalItems: 4, ClosetInUse: 75,
		Streak: 6, BestStreak: 21, DueCount: 2, NeverWorn: 1, SavedOutfitPct: 41,
		Previous:    &service.PeriodSummary{DaysDressed: 59, ClosetInUse: 71},
		Weekly:      []int{3, 0, 7},
		Stats:       service.WardrobeStats{TotalItems: 4, TotalWears: 93, Spend: []service.CurrencySpend{{Total: service.Money{Minor: 27200, Currency: "GBP"}, Wears: 93}}},
		Spend:       &service.CurrencySpend{Total: service.Money{Minor: 27200, Currency: "GBP"}, Wears: 93},
		AvgOutfit:   1.76,
		MostOverdue: &service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Black Jeans"},
		MostWornItems: []service.ItemCount{
			{Item: chinos, Wears: 30, LastWorn: day}, {Item: tee, Wears: 25, LastWorn: day},
		},
		MostWornOutfits: []service.OutfitCount{{Outfit: office, Wears: 14, LastWorn: day}},
		BestValue:       &service.ItemCostPerWear{Item: chinos, Cost: service.Money{Minor: 83, Currency: "GBP"}},
		Neglected:       &service.Ghost{Item: coat, LastWorn: day.AddDate(0, -5, 0)},
		CostPerWear: []service.CostPerWearRow{
			{ItemCostPerWear: service.ItemCostPerWear{Item: coat, Cost: service.Money{Minor: 5500, Currency: "GBP"}}, WearsToTarget: 216},
			{ItemCostPerWear: service.ItemCostPerWear{Item: chinos, Cost: service.Money{Minor: 83, Currency: "GBP"}}, PaidOff: true},
		},
		Ghosts: []service.Ghost{{Item: dress}, {Item: coat, LastWorn: day.AddDate(0, -5, 0)}},
		Facts: service.Facts{
			HasFavourites: true, FavouriteItemsPct: 25, FavouriteWearsPct: 38,
			HasWeekday: true, BusiestWeekday: time.Friday, TopColour: "Navy",
			PairA: &chinos, PairB: &tee, PairCount: 22,
		},
		Categories: []service.CategoryCount{{Category: "Dresses", Items: 1}, {Category: "Tops", Items: 1, ItemsWorn: 1, Wears: 25}},
		SeasonFavourites: []service.SeasonFavourites{
			{Season: service.SeasonWinter, Current: true, Days: 20, Items: []service.ItemCount{{Item: coat, Wears: 12}}, Outfit: &service.OutfitCount{Outfit: office, Wears: 4}},
			{Season: service.SeasonSpring, Days: 15, Items: []service.ItemCount{{Item: chinos, Wears: 9}}},
			{Season: service.SeasonSummer, Days: 30, Items: []service.ItemCount{{Item: tee, Wears: 22}}},
			{Season: service.SeasonAutumn},
		},
		YearRoundCore: []service.Item{chinos},
	}
	allTime := full
	allTime.Range, allTime.RangeDays, allTime.Previous = service.InsightsRangeAll, 0, nil
	allSaved := full
	allSaved.SavedOutfitPct = 100

	tests := []struct {
		name    string
		view    pages.InsightsView
		want    []string
		notWant []string
	}{
		{
			name: "empty wardrobe",
			view: pages.InsightsView{Insights: service.Insights{Range: service.InsightsRange90d, RangeDays: 90}},
			want: []string{
				"<!doctype html>", "Insights",
				"Nothing logged in the last 90 days yet",
				"Add prices and log wears to see cost per wear.",
				"No closet ghosts",
				"Analyse my wardrobe",
				"Add prices to your items",
				"Log wears to see this",
				"Log wears to see your favourites rise.",
			},
			notWant: []string{"Fun facts", `id="worth-a-look"`, `id="season-favourites"`, "▲", "▼"},
		},
		{
			name: "full page",
			view: pages.InsightsView{
				Insights:  full,
				Occasions: []service.OccasionCount{{Occasion: service.Occasion{Name: "Work"}, Count: 32}},
				Analysis:  service.WardrobeAnalysisState{Status: service.WardrobeAnalysisDone, Result: ai.WardrobeAnalysis{Summary: "Solid basics."}},
			},
			want: []string{
				`id="insights"`,
				"68 of 90 days", "and reached for 3 of your 4 pieces.",
				"Compared with the previous 90 days",
				"6-day streak", "best 21 days", "9 days more than last period",
				`hx-get="/insights?range=30d"`, `hx-select="#insights"`, `hx-target="#insights"`, `hx-push-url="true"`,
				`href="/insights?range=all"`, `aria-current="page"`,
				"Days dressed", "▲ 9", "75% of days logged",
				"Closet in use", "75%", "▲ 4 pts",
				"Avg outfit", ">1.8 <span", "all-time", "2.92", "272.00 GBP spent",
				`id="worth-a-look"`, "2 items due a wash", "Black Jeans", `href="/wardrobe?due=1"`,
				"2 closet ghosts", "1 never worn · triage below", "Not worn in the last 90 days.",
				"Wool Overcoat", fmt.Sprintf(`href="/outfits/new?items=%s"`, coat.ID), "Style it",
				`id="most-worn-items"`, `id="most-worn-outfits"`, "Mint Chinos", "30×", "Friday office", "14×",
				"Best pair", "worn together 22×",
				"41% of your dressed days used a saved outfit", "Save one",
				`id="season-favourites"`, "Winter", "NOW", "Go-to outfit", "Nothing logged yet", "Year-round core",
				`id="cost-per-wear"`, "Paid off = under 1.00 GBP per wear", "216 to go", "Paid off", "best value",
				"data-cost-per-wear-card",
				`id="by-category"`, "0/1", "1/1</b>", "· 25 wears",
				`id="by-occasion"`, "Work · 32",
				"Fun facts", "38%", "Navy", "You get dressed most on", "Fridays",
				`id="closet-ghosts"`, "Never worn · 1", "Dormant · 1", "Lilac Dress",
				fmt.Sprintf(`hx-post="/items/%s/wear"`, dress.ID), fmt.Sprintf(`hx-post="/items/%s/archive"`, dress.ID),
				"Ask the stylist", "Solid basics.",
			},
			notWant: []string{
				"each wear cost you", "Avg cost / wear", `uppercase">Wears<`, `uppercase">Due a wash<`,
				"The awards", "MVP item", "Signature outfit", "Build an outfit from these",
			},
		},
		{
			name:    "all time hides comparisons",
			view:    pages.InsightsView{Insights: allTime},
			want:    []string{">68 days</span>", "Never worn. Give each one a job"},
			notWant: []string{"Compared with", "▲", "▼", "more days than last period", "% of days logged"},
		},
		{
			name:    "every day used a saved outfit",
			view:    pages.InsightsView{Insights: allSaved},
			notWant: []string{"Save one"},
		},
		{
			name: "paid off copy uses the main currency and singular deltas",
			view: pages.InsightsView{Insights: service.Insights{
				Range: service.InsightsRange30d, RangeDays: 30, DaysDressed: 5, ClosetInUse: 41,
				Previous: &service.PeriodSummary{DaysDressed: 4, ClosetInUse: 40},
				Spend:    &service.CurrencySpend{Total: service.Money{Minor: 9000, Currency: "EUR"}, Wears: 9},
				CostPerWear: []service.CostPerWearRow{
					{ItemCostPerWear: service.ItemCostPerWear{Item: coat, Cost: service.Money{Minor: 5500, Currency: "GBP"}}, WearsToTarget: 216},
				},
			}},
			want:    []string{"Paid off = under 1.00 EUR per wear", "▲ 1 day more than last period", "▲ 1 pt<"},
			notWant: []string{"1 days", "1 pts"},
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
