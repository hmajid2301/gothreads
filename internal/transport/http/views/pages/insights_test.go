package pages_test

import (
	"fmt"
	"slices"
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
		Streak: 6, BestStreak: 21, DueCount: 2, NeverWorn: 1,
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
			{ItemCostPerWear: service.ItemCostPerWear{Item: coat, Cost: service.Money{Minor: 5500, Currency: "GBP"}, Net: netOf(coat)}, WearsToTarget: 216},
			{ItemCostPerWear: service.ItemCostPerWear{Item: chinos, Cost: service.Money{Minor: 83, Currency: "GBP"}, Net: netOf(chinos)}, PaidOff: true},
		},
		Ghosts: []service.Ghost{{Item: dress}, {Item: coat, LastWorn: day.AddDate(0, -5, 0), DaysUnworn: 153}},
		Facts: service.Facts{
			HasFavourites: true, FavouriteItemsPct: 25, FavouriteWearsPct: 38,
			HasWeekday: true, BusiestWeekday: time.Friday, TopColour: "Navy", TopBrand: "Uniqlo", TopMaterial: "Cotton",
			PairA: &chinos, PairB: &tee, PairCount: 22,
		},
		Categories: []service.CategoryCount{{Category: "Dresses", Items: 1}, {Category: "Tops", Items: 1, ItemsWorn: 1, Wears: 25}},
		Swatches:   []service.SwatchCount{{Swatch: "Navy", Items: 2}, {Swatch: "Pink", Items: 1}},
		SeasonFavourites: []service.SeasonFavourites{
			{Season: service.SeasonWinter, Current: true, Days: 20, Items: []service.ItemCount{{Item: coat, Wears: 12}}, Outfit: &service.OutfitCount{Outfit: office, Wears: 4}},
			{Season: service.SeasonSpring, Days: 15, Items: []service.ItemCount{{Item: chinos, Wears: 9}}},
			{Season: service.SeasonSummer, Days: 30, Items: []service.ItemCount{{Item: tee, Wears: 22}}},
			{Season: service.SeasonAutumn},
		},
		YearRoundCore: []service.Item{chinos},
		Weekdays:      [7]int{2, 3, 1, 0, 9, 4, 0},
		OutfitRepeat:  service.OutfitRepeat{SavedDays: 28, NewDays: 40},
		InOut:         service.InOut{Added: 5, Left: 2, Spend: []service.Money{{Minor: 45000, Currency: "GBP"}, {Minor: 5000, Currency: "EUR"}}},
		Brands: service.Brands{
			ByWears:  []service.BrandCount{{Brand: "Uniqlo", Wears: 40, Pieces: 1}, {Brand: "Levi's", Wears: 30, Pieces: 2}},
			ByPieces: []service.BrandCount{{Brand: "Levi's", Wears: 30, Pieces: 2}, {Brand: "Uniqlo", Wears: 40, Pieces: 1}},
		},
		Materials: []service.MaterialShare{{Name: "Cotton", Percent: 70}, {Name: "Wool", Percent: 30}},
	}
	allTime := full
	allTime.Range, allTime.RangeDays, allTime.Previous = service.InsightsRangeAll, 0, nil
	quiet := full
	quiet.InOut, quiet.Brands, quiet.Materials = service.InOut{}, service.Brands{}, nil
	tied := full
	tied.Weekdays, tied.Facts.HasWeekday = [7]int{3, 0, 3, 1, 0, 0, 0}, false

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
				"Log a few wears and this fills up.",
				"Add prices and log wears to see cost per wear.",
				"No closet ghosts",
				"Analyse my wardrobe",
				"Log wears to see your favourites rise.",
				`<section id="insight-cards" hidden></section>`,
			},
			notWant: []string{"Fun facts", `id="weekly"`, `id="by-weekday"`, `id="top-brands"`, `id="material-mix"`, `id="season-favourites"`, "▲", "▼"},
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
				"Your last 90 days, compared with the previous 90 days",
				"Logging streak", "6 days", "best 21 days",
				`hx-get="/insights?range=30d"`, `hx-select="#insights"`, `hx-target="#insights"`, `hx-push-url="true"`,
				`href="/insights?range=all"`, `aria-current="page"`,
				"Days dressed", "▲ 9", "75% of days",
				"Wardrobe worn", "75%", "▲ 4 pts", "3 of 4 pieces",
				"Avg outfit", ">1.8 <span", "all-time", "£2.92", "£272 spent",
				`id="weekly"`, "Days dressed per week", "data-week-bar",
				"Not worn in the last 90 days.",
				"Wool Overcoat", fmt.Sprintf(`href="/outfits/new?items=%s"`, coat.ID),
				`id="most-worn-items"`, `id="most-worn-outfits"`, "Mint Chinos", "30 wears", "last worn 14 Dec", "Friday office", "14 wears",
				"bg-surface text-muted-foreground flex items-center justify-center overflow-hidden",
				"Best pair: <b>Mint Chinos + Bubblegum Tee</b>, worn together 22 times", "bg-secondary text-ink mt-3",
				"Outfit repeats", "41%", "28 saved-outfit days · 40 new combinations",
				"In vs out", "+5", "−2", "net +3 · £450 · €50 on new pieces",
				`id="by-weekday"`, "Days dressed by weekday", `data-weekday="Fri"`, `aria-label="Fri: 9 days"`, "bg-primary",
				`id="top-brands"`, "By wears", "By pieces", "Uniqlo", "40 wears", "2 pieces",
				`id="material-mix"`, "Material mix", "Cotton 70%", "Wool 30%",
				"Top brand", "Most worn material",
				`id="season-favourites"`, "Winter", "NOW", "Go-to outfit", "Nothing logged yet", "Year-round core",
				`id="cost-per-wear"`, "All-time wears, after repairs and sales, each in its own currency. Paid off = under £1.00 per wear.", ">Net cost<", "£220", "£55.00", "216 to go", "Paid off", "best value",
				"data-cost-per-wear-card",
				`id="by-category"`, "0/1", "1/1</b>", "· 25 wears",
				`id="by-colour"`, "Colours", "3 pieces", "data-paint-chip", "bg-swatch-navy", "bg-swatch-pink", ">Navy<", ">2<", ">Pink<", "basis-40", "basis-28",
				`id="by-occasion"`, "Work · 32",
				"Fun facts", "38%", "Navy", "You get dressed most on", "Fridays",
				`id="closet-ghosts"`, "Never worn · 1", "Longest unworn · 1", "Lilac Dress", "153 days since last wear · £220",
				fmt.Sprintf(`hx-post="/items/%s/wear"`, dress.ID), fmt.Sprintf(`hx-post="/items/%s/archive"`, dress.ID),
				"Ask the stylist", "Solid basics.",
			},
			notWant: []string{
				`stroke-dasharray`, `id="gaps"`, "What would add the most outfits", "worn_on",
				`id="worth-a-look"`, "due a wash", "triage below",
				"each wear cost you", "Avg cost / wear", `uppercase">Wears<`, `uppercase">Due a wash<`,
				"The awards", "MVP item", "Signature outfit", "Build an outfit from these",
				"🏆", "👑", "👯", "👻", "📅", "✨ Style", "💸", "💡", "⭐", "Dormant", "220.00 GBP", " · 30×", "rank · ",
				"data-net-price", "data-net-excluded", "recovered",
			},
		},
		{
			name:    "all time hides comparisons",
			view:    pages.InsightsView{Insights: allTime},
			want:    []string{"Your all time", "Never worn. Give each one a job"},
			notWant: []string{"Compared with", "▲", "▼", "% of days"},
		},
		{
			name:    "tied weekdays highlight every top bar and name no busiest day",
			view:    pages.InsightsView{Insights: tied},
			want:    []string{`aria-label="Mon: 3 days"`, `aria-label="Wed: 3 days"`},
			notWant: []string{"You get dressed most on"},
		},
		{
			name:    "nothing came or went and no brands or materials",
			view:    pages.InsightsView{Insights: quiet},
			want:    []string{"In vs out", "Nothing came or went"},
			notWant: []string{`id="top-brands"`, `id="material-mix"`, "on new pieces"},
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
			want:    []string{"Paid off = under €1.00 per wear", "▲ 1 pt<"},
			notWant: []string{"1 days", "1 pts"},
		},
		{
			name: "priced but never worn",
			view: pages.InsightsView{
				Insights: service.Insights{
					Range: service.InsightsRange90d,
					Spend: &service.CurrencySpend{Total: service.Money{Minor: 8500, Currency: "GBP"}},
				},
				Inbox: service.InboxView{HasWears: true},
			},
			want: []string{"£85 spent, wear your priced items to see this", "No days logged in this range"},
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
			if tt.view.Insights.DaysDressed > 0 {
				top, ties := slices.Max(tt.view.Insights.Weekdays[:]), 0
				for _, n := range tt.view.Insights.Weekdays {
					if n == top && n > 0 {
						ties++
					}
				}
				assert.Equal(t, ties, strings.Count(html, "w-full rounded-t-md border-2 bg-primary"), "every top weekday bar is highlighted")
			}
			assert.NotContains(t, html, ":class", "htmx snapshots this page for Back, so Alpine toggles attributes, not classes")
		})
	}
}

func TestUnitInsightsNetCost(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	boots := service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Chelsea Boots", Category: "Shoes", WearCount: 10, Price: gbp(8000),
		RepairCosts: []service.RepairCost{
			{Total: *gbp(2500), Repairs: 1},
			{Total: service.Money{Minor: 1500, Currency: "EUR"}, Repairs: 1},
		},
	}
	leftOn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jacket := service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Denim Jacket", Category: "Outerwear", WearCount: 10, Price: gbp(8000), Archived: true,
		RepairCosts: []service.RepairCost{{Total: *gbp(2500), Repairs: 1}},
		Archive:     service.ArchiveDetails{Destination: "sold", Amount: gbp(3000), LeftOn: &leftOn},
	}
	gift := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Gift Scarf", Category: "Accessories", Archived: true, Archive: service.ArchiveDetails{Destination: "donated", LeftOn: &leftOn}}
	jacketNet, jacketPerWear := netOf(jacket), service.Money{Minor: 750, Currency: "GBP"}
	spend := &service.CurrencySpend{Total: service.Money{Minor: 10500, Currency: "GBP"}, Wears: 10}

	tests := []struct {
		name    string
		in      service.Insights
		want    []string
		notWant []string
	}{
		{
			name: "subline shows spent and recovered",
			in: service.Insights{
				Range: service.InsightsRange90d, Spend: spend,
				Money: &service.CurrencyMoney{Currency: "GBP", Spent: service.Money{Minor: 124000, Currency: "GBP"}, Recovered: service.Money{Minor: 8500, Currency: "GBP"}},
			},
			want: []string{"£10.50", "£1,240 spent · £85 recovered"},
		},
		{
			name: "subline leaves out zero recovered",
			in: service.Insights{
				Range: service.InsightsRange90d, Spend: spend,
				Money: &service.CurrencyMoney{Currency: "GBP", Spent: service.Money{Minor: 124000, Currency: "GBP"}, Recovered: service.Money{Currency: "GBP"}},
			},
			want:    []string{"£1,240 spent<"},
			notWant: []string{"recovered"},
		},
		{
			name: "cost per wear says which currency it covers when there are several",
			in: service.Insights{
				Range: service.InsightsRange90d, Spend: spend,
				Stats: service.WardrobeStats{Spend: []service.CurrencySpend{*spend, {Total: service.Money{Minor: 5000, Currency: "EUR"}, Wears: 4}}},
			},
			want:    []string{"£10.50", "£105 spent · GBP pieces only"},
			notWant: []string{"€"},
		},
		{
			name: "net cost column, price line and excluded info",
			in: service.Insights{
				Range: service.InsightsRange90d, Spend: spend,
				CostPerWear: []service.CostPerWearRow{
					{ItemCostPerWear: service.ItemCostPerWear{Item: boots, Cost: service.Money{Minor: 1050, Currency: "GBP"}, Net: netOf(boots)}, WearsToTarget: 95},
				},
			},
			want: []string{
				">Net cost<", "£105", "price £80", "£10.50", "95 to go",
				`title="1 repair in EUR not included"`, `aria-label="1 repair in EUR not included"`, "ⓘ",
				"net £105 · worn 10×",
			},
		},
		{
			name: "leaving card lists what left this period",
			in: service.Insights{
				Range: service.InsightsRange90d,
				Leaving: &service.LeavingSummary{
					Count: 2,
					Recent: []service.LeftItem{
						{Item: jacket, Net: &jacketNet, PerWear: &jacketPerWear},
						{Item: gift},
					},
				},
			},
			want: []string{
				"Left this period", `href="/wardrobe?archived=1"`, "See all",
				fmt.Sprintf(`href="/items/%s"`, jacket.ID), "Denim Jacket", "net £75 · £7.50/wear", "Sold · £30",
				"Gift Scarf", "no price",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Insights(pages.InsightsView{Insights: tt.in, Inbox: service.InboxView{HasWears: true}}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func netOf(item service.Item) service.NetCost {
	net, _ := service.ItemNetCost(item)
	return net
}
