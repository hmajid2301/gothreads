package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitSummarizeWardrobe(t *testing.T) {
	t.Parallel()

	tee := item("Tee", "Tops", 10, &service.Money{Minor: 2000, Currency: "GBP"})
	jeans := item("Jeans", "Bottoms", 4, &service.Money{Minor: 6000, Currency: "GBP"})
	boots := item("Boots", "Shoes", 0, &service.Money{Minor: 15000, Currency: "EUR"})
	scarf := item("Scarf", "", 1, nil)

	tests := []struct {
		name  string
		items []service.Item
		want  service.WardrobeStats
	}{
		{
			name:  "empty wardrobe",
			items: nil,
			want:  service.WardrobeStats{},
		},
		{
			name:  "mixed currencies, unpriced and unworn items",
			items: []service.Item{scarf, boots, jeans, tee},
			want: service.WardrobeStats{
				TotalItems: 4,
				TotalWears: 15,
				Spend: []service.CurrencySpend{
					{Total: service.Money{Minor: 15000, Currency: "EUR"}, Wears: 0},
					{Total: service.Money{Minor: 8000, Currency: "GBP"}, Wears: 14},
				},
				MostWorn:  []service.Item{tee, jeans, scarf},
				LeastWorn: []service.Item{boots, scarf, jeans, tee},
				Categories: []service.CategoryCount{
					{Category: "Bottoms", Items: 1, Wears: 4},
					{Category: "Other", Items: 1, Wears: 1},
					{Category: "Shoes", Items: 1, Wears: 0},
					{Category: "Tops", Items: 1, Wears: 10},
				},
			},
		},
		{
			name: "ranked lists cap at five and tie-break by name",
			items: []service.Item{
				item("F", "Tops", 1, nil), item("E", "Tops", 1, nil), item("D", "Tops", 1, nil),
				item("C", "Tops", 1, nil), item("B", "Tops", 1, nil), item("A", "Tops", 1, nil),
			},
			want: service.WardrobeStats{
				TotalItems: 6,
				TotalWears: 6,
				MostWorn: []service.Item{
					item("A", "Tops", 1, nil), item("B", "Tops", 1, nil), item("C", "Tops", 1, nil),
					item("D", "Tops", 1, nil), item("E", "Tops", 1, nil),
				},
				LeastWorn: []service.Item{
					item("A", "Tops", 1, nil), item("B", "Tops", 1, nil), item("C", "Tops", 1, nil),
					item("D", "Tops", 1, nil), item("E", "Tops", 1, nil),
				},
				Categories: []service.CategoryCount{{Category: "Tops", Items: 6, Wears: 6}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.SummarizeWardrobe(tt.items))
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
			name: "priced worn item",
			items: []service.Item{
				item("Tee", "Tops", 2, gbp(10000)),
			},
			want: []service.ItemCostPerWear{
				{Item: item("Tee", "Tops", 2, gbp(10000)), Cost: service.Money{Minor: 5000, Currency: "GBP"}},
			},
		},
		{
			name: "excludes unpriced and never-worn items",
			items: []service.Item{
				item("Scarf", "Accessories", 5, nil),
				item("Boots", "Shoes", 0, gbp(15000)),
				item("Tee", "Tops", 2, gbp(10000)),
			},
			want: []service.ItemCostPerWear{
				{Item: item("Tee", "Tops", 2, gbp(10000)), Cost: service.Money{Minor: 5000, Currency: "GBP"}},
			},
		},
		{
			name: "orders highest cost first and ties by name ascending",
			items: []service.Item{
				item("Zed", "Tops", 2, gbp(10000)),
				item("Alpha", "Tops", 4, gbp(20000)),
				item("Mid", "Tops", 1, gbp(10000)),
				item("Cheap", "Tops", 100, gbp(10000)),
			},
			want: []service.ItemCostPerWear{
				{Item: item("Mid", "Tops", 1, gbp(10000)), Cost: service.Money{Minor: 10000, Currency: "GBP"}},
				{Item: item("Alpha", "Tops", 4, gbp(20000)), Cost: service.Money{Minor: 5000, Currency: "GBP"}},
				{Item: item("Zed", "Tops", 2, gbp(10000)), Cost: service.Money{Minor: 5000, Currency: "GBP"}},
				{Item: item("Cheap", "Tops", 100, gbp(10000)), Cost: service.Money{Minor: 100, Currency: "GBP"}},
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

func item(name, category string, wears int, price *service.Money) service.Item {
	return service.Item{Name: name, Category: category, WearCount: wears, Price: price}
}
