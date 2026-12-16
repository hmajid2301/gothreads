package service

import (
	"cmp"
	"slices"
)

const rankedListSize = 5

type WardrobeStats struct {
	TotalItems int
	TotalWears int
	Spend []CurrencySpend
	MostWorn   []Item
	LeastWorn  []Item
	Categories []CategoryCount
}

type CurrencySpend struct {
	Total Money
	Wears int
}

func (s CurrencySpend) PerWear() (Money, bool) {
	if s.Wears < 1 {
		return Money{}, false
	}
	return s.Total.PerWear(s.Wears), true
}

type CategoryCount struct {
	Category string
	Items    int
	Wears    int
}

type ItemCostPerWear struct {
	Item Item
	Cost Money
}

func CostPerWear(items []Item) []ItemCostPerWear {
	var ranked []ItemCostPerWear
	for _, item := range items {
		if item.Price == nil || item.WearCount < 1 {
			continue
		}
		ranked = append(ranked, ItemCostPerWear{Item: item, Cost: item.Price.PerWear(item.WearCount)})
	}

	slices.SortStableFunc(ranked, func(a, b ItemCostPerWear) int {
		return cmp.Or(cmp.Compare(b.Cost.Minor, a.Cost.Minor), cmp.Compare(a.Item.Name, b.Item.Name))
	})

	return ranked
}

func SummarizeWardrobe(items []Item) WardrobeStats {
	stats := WardrobeStats{TotalItems: len(items)}
	spend := map[string]*CurrencySpend{}
	categories := map[string]*CategoryCount{}

	for _, item := range items {
		stats.TotalWears += item.WearCount

		if item.Price != nil {
			s, ok := spend[item.Price.Currency]
			if !ok {
				s = &CurrencySpend{Total: Money{Currency: item.Price.Currency}}
				spend[item.Price.Currency] = s
			}
			s.Total.Minor += item.Price.Minor
			s.Wears += item.WearCount
		}

		name := cmp.Or(item.Category, "Other")
		c, ok := categories[name]
		if !ok {
			c = &CategoryCount{Category: name}
			categories[name] = c
		}
		c.Items++
		c.Wears += item.WearCount
	}

	for _, s := range spend {
		stats.Spend = append(stats.Spend, *s)
	}
	slices.SortFunc(stats.Spend, func(a, b CurrencySpend) int { return cmp.Compare(a.Total.Currency, b.Total.Currency) })

	for _, c := range categories {
		stats.Categories = append(stats.Categories, *c)
	}
	slices.SortFunc(stats.Categories, func(a, b CategoryCount) int { return cmp.Compare(a.Category, b.Category) })

	byName := func(a, b Item) int { return cmp.Compare(a.Name, b.Name) }

	worn := slices.DeleteFunc(slices.Clone(items), func(i Item) bool { return i.WearCount == 0 })
	slices.SortStableFunc(worn, func(a, b Item) int { return cmp.Or(cmp.Compare(b.WearCount, a.WearCount), byName(a, b)) })
	stats.MostWorn = top(worn)

	least := slices.Clone(items)
	slices.SortStableFunc(least, func(a, b Item) int { return cmp.Or(cmp.Compare(a.WearCount, b.WearCount), byName(a, b)) })
	stats.LeastWorn = top(least)

	return stats
}

func top(items []Item) []Item {
	if len(items) == 0 {
		return nil
	}
	return items[:min(len(items), rankedListSize)]
}
