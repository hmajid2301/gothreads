package service

import (
	"cmp"
	"slices"
)

const rankedListSize = 5

// WardrobeStats is the first-wave wardrobe analytics, derived from the item list.
type WardrobeStats struct {
	TotalItems int
	TotalWears int
	// Spend has one entry per currency, sorted by code; prices are never converted.
	Spend []CurrencySpend
	// MostWorn skips never-worn items; LeastWorn includes them.
	MostWorn   []Item
	LeastWorn  []Item
	Categories []CategoryCount
}

// CurrencySpend is the total price of items in one currency and how often they were worn.
type CurrencySpend struct {
	Total Money
	Wears int
}

// PerWear is total spend over total wears; false until something priced is worn.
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

// SummarizeWardrobe aggregates the caller's items. Uncategorised items count as "Other".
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
