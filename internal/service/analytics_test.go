package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitItemNetCost(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) service.Money { return service.Money{Minor: minor, Currency: "GBP"} }

	tests := []struct {
		name          string
		item          service.Item
		want          service.NetCost
		wantOK        bool
		wantBreakdown bool
		wantProfit    bool
	}{
		{
			name:   "price only has no breakdown",
			item:   priced(gbp(8000)),
			want:   service.NetCost{Price: gbp(8000), Repairs: gbp(0), Recovered: gbp(0), Net: gbp(8000)},
			wantOK: true,
		},
		{
			name:          "repairs in the same currency are added",
			item:          withRepairs(priced(gbp(8000)), service.RepairCost{Total: gbp(2500), Repairs: 2}),
			want:          service.NetCost{Price: gbp(8000), Repairs: gbp(2500), Recovered: gbp(0), Net: gbp(10500)},
			wantOK:        true,
			wantBreakdown: true,
		},
		{
			name:          "a sale is taken off",
			item:          withArchive(withRepairs(priced(gbp(8000)), service.RepairCost{Total: gbp(2500), Repairs: 1}), "sold", gbp(3000)),
			want:          service.NetCost{Price: gbp(8000), Repairs: gbp(2500), Recovered: gbp(3000), Net: gbp(7500)},
			wantOK:        true,
			wantBreakdown: true,
		},
		{
			name:          "a refund is taken off",
			item:          withArchive(priced(gbp(8000)), "returned", gbp(8000)),
			want:          service.NetCost{Price: gbp(8000), Repairs: gbp(0), Recovered: gbp(8000), Net: gbp(0)},
			wantOK:        true,
			wantBreakdown: true,
		},
		{
			name: "a repair in another currency is excluded with a count",
			item: withRepairs(priced(gbp(8000)), service.RepairCost{Total: service.Money{Minor: 1500, Currency: "EUR"}, Repairs: 1}, service.RepairCost{Total: gbp(500), Repairs: 1}),
			want: service.NetCost{
				Price: gbp(8000), Repairs: gbp(500), Recovered: gbp(0), Net: gbp(8500),
				Excluded: []service.Excluded{{Kind: service.ExcludedRepair, Count: 1, Total: service.Money{Minor: 1500, Currency: "EUR"}}},
			},
			wantOK:        true,
			wantBreakdown: true,
		},
		{
			name: "a sale in another currency is excluded",
			item: withArchive(priced(gbp(8000)), "sold", service.Money{Minor: 2000, Currency: "USD"}),
			want: service.NetCost{
				Price: gbp(8000), Repairs: gbp(0), Recovered: gbp(0), Net: gbp(8000),
				Excluded: []service.Excluded{{Kind: service.ExcludedSale, Count: 1, Total: service.Money{Minor: 2000, Currency: "USD"}}},
			},
			wantOK:        true,
			wantBreakdown: true,
		},
		{
			name: "no price has no net cost",
			item: withRepairs(service.Item{}, service.RepairCost{Total: gbp(2500), Repairs: 1}),
		},
		{
			name:          "a negative net is a profit",
			item:          withArchive(priced(gbp(3000)), "sold", gbp(4500)),
			want:          service.NetCost{Price: gbp(3000), Repairs: gbp(0), Recovered: gbp(4500), Net: gbp(-1500)},
			wantOK:        true,
			wantBreakdown: true,
			wantProfit:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := service.ItemNetCost(tt.item)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantBreakdown, got.HasBreakdown())
			assert.Equal(t, tt.wantProfit, got.Profit())
		})
	}
}

func TestUnitNetCostPerWear(t *testing.T) {
	t.Parallel()

	net := func(minor int64) service.NetCost {
		return service.NetCost{Net: service.Money{Minor: minor, Currency: "GBP"}}
	}

	tests := []struct {
		name        string
		net         service.NetCost
		wears       int
		want        service.Money
		wantOK      bool
		wantPaidOff bool
	}{
		{name: "zero wears", net: net(8000), wears: 0},
		{name: "zero wears with a profit is paid off", net: net(-1500), wears: 0, wantPaidOff: true},
		{name: "a profit clamps at zero", net: net(-1500), wears: 3, want: service.Money{Minor: 0, Currency: "GBP"}, wantOK: true, wantPaidOff: true},
		{name: "zero net is paid off", net: net(0), wears: 2, want: service.Money{Minor: 0, Currency: "GBP"}, wantOK: true, wantPaidOff: true},
		{name: "0.80 per wear is paid off", net: net(800), wears: 10, want: service.Money{Minor: 80, Currency: "GBP"}, wantOK: true, wantPaidOff: true},
		{name: "1.00 exactly is paid off", net: net(1000), wears: 10, want: service.Money{Minor: 100, Currency: "GBP"}, wantOK: true, wantPaidOff: true},
		{name: "1.01 is not paid off", net: net(1010), wears: 10, want: service.Money{Minor: 101, Currency: "GBP"}, wantOK: true},
		{name: "rounds half up like Money.PerWear", net: net(1000), wears: 3, want: service.Money{Minor: 333, Currency: "GBP"}, wantOK: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := tt.net.PerWear(tt.wears)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantPaidOff, tt.net.PaidOff(tt.wears))
		})
	}
}

func TestUnitNetCostWearsToPayOff(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		net   int64
		wears int
		want  int
	}{
		{name: "£140 after 23 wears", net: 14000, wears: 23, want: 117},
		{name: "one wear short", net: 1000, wears: 9, want: 1},
		{name: "already paid off", net: 800, wears: 10, want: 0},
		{name: "never worn", net: 500, wears: 0, want: 5},
		{name: "a profit is paid off", net: -1500, wears: 0, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			net := service.NetCost{Net: service.Money{Minor: tt.net, Currency: "GBP"}}

			got := net.WearsToPayOff(tt.wears)

			assert.Equal(t, tt.want, got)
			assert.True(t, net.PaidOff(tt.wears+got))
		})
	}
}

func TestUnitExcludedString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		excluded service.Excluded
		want     string
	}{
		{name: "one repair", excluded: service.Excluded{Kind: service.ExcludedRepair, Count: 1, Total: service.Money{Currency: "EUR"}}, want: "1 repair in EUR not included"},
		{name: "two repairs", excluded: service.Excluded{Kind: service.ExcludedRepair, Count: 2, Total: service.Money{Currency: "EUR"}}, want: "2 repairs in EUR not included"},
		{name: "sale", excluded: service.Excluded{Kind: service.ExcludedSale, Count: 1, Total: service.Money{Currency: "USD"}}, want: "sale in USD not included"},
		{name: "refund", excluded: service.Excluded{Kind: service.ExcludedRefund, Count: 1, Total: service.Money{Currency: "USD"}}, want: "refund in USD not included"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.excluded.String())
		})
	}
}

func TestUnitSummarizeWardrobe(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	tee := item("Tee", "Tops", 10, gbp(2000))
	jeans := item("Jeans", "Bottoms", 4, gbp(6000))
	boots := item("Boots", "Shoes", 0, &service.Money{Minor: 15000, Currency: "EUR"})
	scarf := item("Scarf", "", 1, nil)

	tests := []struct {
		name string
		in   service.SummarizeWardrobeInput
		want service.WardrobeStats
	}{
		{
			name: "empty wardrobe",
			want: service.WardrobeStats{},
		},
		{
			name: "mixed currencies, unpriced and unworn items",
			in:   service.SummarizeWardrobeInput{Active: []service.Item{scarf, boots, jeans, tee}},
			want: service.WardrobeStats{
				TotalItems: 4,
				TotalWears: 15,
				Spend: []service.CurrencySpend{
					{Total: service.Money{Minor: 15000, Currency: "EUR"}, Wears: 0},
					{Total: service.Money{Minor: 8000, Currency: "GBP"}, Wears: 14},
				},
				Money: []service.CurrencyMoney{
					{Currency: "EUR", Spent: service.Money{Minor: 15000, Currency: "EUR"}, Recovered: service.Money{Currency: "EUR"}},
					{Currency: "GBP", Spent: service.Money{Minor: 8000, Currency: "GBP"}, Recovered: service.Money{Currency: "GBP"}},
				},
				Categories: []service.CategoryCount{
					{Category: "Bottoms", Items: 1, Wears: 4},
					{Category: "Other", Items: 1, Wears: 1},
					{Category: "Shoes", Items: 1, Wears: 0},
					{Category: "Tops", Items: 1, Wears: 10},
				},
			},
		},
		{
			name: "spent includes archived items and repairs, recovered is by currency, spend uses clamped net of active items",
			in: service.SummarizeWardrobeInput{
				Active: []service.Item{
					withRepairs(jeans, service.RepairCost{Total: service.Money{Minor: 1000, Currency: "GBP"}, Repairs: 1}, service.RepairCost{Total: service.Money{Minor: 1500, Currency: "EUR"}, Repairs: 1}),
					withRepairs(scarf, service.RepairCost{Total: service.Money{Minor: 500, Currency: "GBP"}, Repairs: 1}),
				},
				Archived: []service.Item{
					withArchive(item("Coat", "Outerwear", 3, gbp(5000)), "sold", service.Money{Minor: 9000, Currency: "GBP"}),
					withArchive(item("Bag", "Accessories", 0, nil), "sold", service.Money{Minor: 2000, Currency: "USD"}),
				},
			},
			want: service.WardrobeStats{
				TotalItems: 2,
				TotalWears: 5,
				Spend: []service.CurrencySpend{
					{Total: service.Money{Minor: 7000, Currency: "GBP"}, Wears: 4},
				},
				Money: []service.CurrencyMoney{
					{Currency: "EUR", Spent: service.Money{Minor: 1500, Currency: "EUR"}, Recovered: service.Money{Currency: "EUR"}},
					{Currency: "GBP", Spent: service.Money{Minor: 12500, Currency: "GBP"}, Recovered: service.Money{Minor: 9000, Currency: "GBP"}},
					{Currency: "USD", Spent: service.Money{Currency: "USD"}, Recovered: service.Money{Minor: 2000, Currency: "USD"}},
				},
				Categories: []service.CategoryCount{
					{Category: "Bottoms", Items: 1, Wears: 4},
					{Category: "Other", Items: 1, Wears: 1},
				},
			},
		},
		{
			name: "a profit item adds nothing to spend",
			in:   service.SummarizeWardrobeInput{Active: []service.Item{withArchive(item("Tee", "Tops", 2, gbp(2000)), "sold", service.Money{Minor: 3000, Currency: "GBP"})}},
			want: service.WardrobeStats{
				TotalItems: 1,
				TotalWears: 2,
				Spend:      []service.CurrencySpend{{Total: service.Money{Currency: "GBP"}, Wears: 2}},
				Money: []service.CurrencyMoney{
					{Currency: "GBP", Spent: service.Money{Minor: 2000, Currency: "GBP"}, Recovered: service.Money{Minor: 3000, Currency: "GBP"}},
				},
				Categories: []service.CategoryCount{{Category: "Tops", Items: 1, Wears: 2}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.SummarizeWardrobe(tt.in))
		})
	}
}

func TestUnitCurrencySpend_PerWear(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		spend  service.CurrencySpend
		want   service.Money
		wantOK bool
	}{
		{name: "no wears", spend: service.CurrencySpend{Total: service.Money{Minor: 5000, Currency: "GBP"}}, wantOK: false},
		{name: "rounds half up", spend: service.CurrencySpend{Total: service.Money{Minor: 1000, Currency: "GBP"}, Wears: 3}, want: service.Money{Minor: 333, Currency: "GBP"}, wantOK: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := tt.spend.PerWear()
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCostPerWear(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	row := func(it service.Item, cost int64) service.ItemCostPerWear {
		net, _ := service.ItemNetCost(it)
		return service.ItemCostPerWear{Item: it, Cost: service.Money{Minor: cost, Currency: "GBP"}, Net: net}
	}
	repaired := withRepairs(item("Boots", "Shoes", 2, gbp(10000)), service.RepairCost{Total: service.Money{Minor: 10000, Currency: "GBP"}, Repairs: 1})
	sold := withArchive(item("Coat", "Outerwear", 2, gbp(10000)), "sold", service.Money{Minor: 12000, Currency: "GBP"})

	tests := []struct {
		name  string
		items []service.Item
		want  []service.ItemCostPerWear
	}{
		{
			name:  "empty wardrobe",
			items: nil,
			want:  nil,
		},
		{
			name:  "priced worn item",
			items: []service.Item{item("Tee", "Tops", 2, gbp(10000))},
			want:  []service.ItemCostPerWear{row(item("Tee", "Tops", 2, gbp(10000)), 5000)},
		},
		{
			name: "excludes unpriced and never-worn items",
			items: []service.Item{
				item("Scarf", "Accessories", 5, nil),
				item("Boots", "Shoes", 0, gbp(15000)),
				item("Tee", "Tops", 2, gbp(10000)),
			},
			want: []service.ItemCostPerWear{row(item("Tee", "Tops", 2, gbp(10000)), 5000)},
		},
		{
			name: "orders by net per wear, highest first, ties by name ascending",
			items: []service.Item{
				item("Zed", "Tops", 2, gbp(10000)),
				sold,
				item("Alpha", "Tops", 4, gbp(20000)),
				repaired,
				item("Cheap", "Tops", 100, gbp(10000)),
			},
			want: []service.ItemCostPerWear{
				row(repaired, 10000),
				row(item("Alpha", "Tops", 4, gbp(20000)), 5000),
				row(item("Zed", "Tops", 2, gbp(10000)), 5000),
				row(item("Cheap", "Tops", 100, gbp(10000)), 100),
				row(sold, 0),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.CostPerWear(tt.items))
		})
	}
}

func TestUnitSummarizeOutfitCost(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	eur := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "EUR"} }
	sold := withArchive(item("Coat", "Outerwear", 2, gbp(10000)), "sold", service.Money{Minor: 12000, Currency: "GBP"})

	type line struct {
		name       string
		priced     bool
		perWear    int64
		hasPerWear bool
	}
	tests := []struct {
		name       string
		items      []service.Item
		wantLines  []line
		wantTotals []service.OutfitCostTotal
		wantPriced int
	}{
		{
			name:      "no prices",
			items:     []service.Item{item("Tee", "Tops", 3, nil), item("Jeans", "Bottoms", 1, nil)},
			wantLines: []line{{name: "Tee"}, {name: "Jeans"}},
		},
		{
			name: "sums net cost and per-wear cost of priced pieces",
			items: []service.Item{
				item("Tee", "Tops", 4, gbp(2000)),
				item("Jeans", "Bottoms", 10, gbp(8000)),
				item("Cap", "Accessories", 2, nil),
			},
			wantLines: []line{
				{name: "Tee", priced: true, perWear: 500, hasPerWear: true},
				{name: "Jeans", priced: true, perWear: 800, hasPerWear: true},
				{name: "Cap"},
			},
			wantTotals: []service.OutfitCostTotal{{Cost: *gbp(10000), PerWear: *gbp(1300), HasPerWear: true}},
			wantPriced: 2,
		},
		{
			name:       "never-worn piece counts towards cost but not per wear",
			items:      []service.Item{item("Boots", "Shoes", 0, gbp(15000))},
			wantLines:  []line{{name: "Boots", priced: true}},
			wantTotals: []service.OutfitCostTotal{{Cost: *gbp(15000), PerWear: *gbp(0)}},
			wantPriced: 1,
		},
		{
			name:       "sold at a profit adds nothing",
			items:      []service.Item{sold},
			wantLines:  []line{{name: "Coat", priced: true, hasPerWear: true}},
			wantTotals: []service.OutfitCostTotal{{Cost: *gbp(0), PerWear: *gbp(0), HasPerWear: true}},
			wantPriced: 1,
		},
		{
			name:      "keeps currencies apart in first-seen order",
			items:     []service.Item{item("Tee", "Tops", 2, eur(1000)), item("Jeans", "Bottoms", 2, gbp(4000))},
			wantLines: []line{{name: "Tee", priced: true, perWear: 500, hasPerWear: true}, {name: "Jeans", priced: true, perWear: 2000, hasPerWear: true}},
			wantTotals: []service.OutfitCostTotal{
				{Cost: *eur(1000), PerWear: *eur(500), HasPerWear: true},
				{Cost: *gbp(4000), PerWear: *gbp(2000), HasPerWear: true},
			},
			wantPriced: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.SummarizeOutfitCost(tt.items)

			lines := make([]line, 0, len(got.Lines))
			for _, l := range got.Lines {
				lines = append(lines, line{name: l.Item.Name, priced: l.Priced, perWear: l.PerWear.Minor, hasPerWear: l.HasPerWear})
			}
			assert.Equal(t, tt.wantLines, lines)
			assert.Equal(t, tt.wantTotals, got.Totals)
			assert.Equal(t, tt.wantPriced, got.Priced)
		})
	}
}

func item(name, category string, wears int, price *service.Money) service.Item {
	return service.Item{Name: name, Category: category, WearCount: wears, Price: price}
}

func priced(price service.Money) service.Item {
	return service.Item{Name: "Jacket", WearCount: 10, Price: &price}
}

func withRepairs(it service.Item, costs ...service.RepairCost) service.Item {
	it.RepairCosts = costs
	return it
}

func withArchive(it service.Item, destination string, amount service.Money) service.Item {
	left := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	it.Archived = true
	it.Archive = service.ArchiveDetails{Destination: destination, Amount: &amount, LeftOn: &left}
	return it
}
