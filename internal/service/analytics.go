package service

import (
	"cmp"
	"fmt"
	"slices"
)

type WardrobeStats struct {
	TotalItems int
	TotalWears int
	Spend      []CurrencySpend
	Money      []CurrencyMoney
	Categories []CategoryCount
}

type CurrencySpend struct {
	Total Money
	Wears int
}

type CurrencyMoney struct {
	Currency  string
	Spent     Money
	Recovered Money
}

func (s CurrencySpend) PerWear() (Money, bool) {
	if s.Wears < 1 {
		return Money{}, false
	}
	return s.Total.PerWear(s.Wears), true
}

type CategoryCount struct {
	Category  string
	Items     int
	ItemsWorn int
	Wears     int
}

type SwatchCount struct {
	Swatch string
	Items  int
}

type RepairCost struct {
	Total   Money
	Repairs int
}

const (
	ExcludedRepair = "repair"
	ExcludedSale   = "sale"
	ExcludedRefund = "refund"
)

type NetCost struct {
	Price     Money
	Repairs   Money
	Recovered Money
	Net       Money
	Excluded  []Excluded
}

type Excluded struct {
	Kind  string
	Count int
	Total Money
}

func ItemNetCost(item Item) (NetCost, bool) {
	if item.Price == nil {
		return NetCost{}, false
	}
	currency := item.Price.Currency
	n := NetCost{Price: *item.Price, Repairs: Money{Currency: currency}, Recovered: Money{Currency: currency}}
	for _, rc := range item.RepairCosts {
		if rc.Total.Currency == currency {
			n.Repairs.Minor += rc.Total.Minor
			continue
		}
		n.Excluded = append(n.Excluded, Excluded{Kind: ExcludedRepair, Count: rc.Repairs, Total: rc.Total})
	}
	if a := item.Archive.Amount; a != nil {
		if a.Currency == currency {
			n.Recovered.Minor += a.Minor
		} else {
			n.Excluded = append(n.Excluded, Excluded{Kind: archiveAmountKind(item.Archive.Destination), Count: 1, Total: *a})
		}
	}
	n.Net = Money{Minor: n.Price.Minor + n.Repairs.Minor - n.Recovered.Minor, Currency: currency}
	return n, true
}

func archiveAmountKind(destination string) string {
	if destination == "returned" {
		return ExcludedRefund
	}
	return ExcludedSale
}

func (n NetCost) PerWear(wears int) (Money, bool) {
	if wears < 1 {
		return Money{}, false
	}
	return Money{Minor: max(n.Net.Minor, 0), Currency: n.Net.Currency}.PerWear(wears), true
}

func (n NetCost) Profit() bool {
	return n.Net.Minor < 0
}

func (n NetCost) PaidOff(wears int) bool {
	if n.Net.Minor <= 0 {
		return true
	}
	perWear, ok := n.PerWear(wears)
	return ok && perWear.Minor <= costPerWearTarget
}

func (n NetCost) HasBreakdown() bool {
	return n.Repairs.Minor != 0 || n.Recovered.Minor != 0 || len(n.Excluded) > 0
}

func (e Excluded) String() string {
	if e.Kind == ExcludedRepair {
		noun := "repair"
		if e.Count != 1 {
			noun = "repairs"
		}
		return fmt.Sprintf("%d %s in %s not included", e.Count, noun, e.Total.Currency)
	}
	return fmt.Sprintf("%s in %s not included", e.Kind, e.Total.Currency)
}

type ItemCostPerWear struct {
	Item Item
	Cost Money
	Net  NetCost
}

func CostPerWear(items []Item) []ItemCostPerWear {
	var ranked []ItemCostPerWear
	for _, item := range items {
		net, ok := ItemNetCost(item)
		if !ok {
			continue
		}
		cost, ok := net.PerWear(item.WearCount)
		if !ok {
			continue
		}
		ranked = append(ranked, ItemCostPerWear{Item: item, Cost: cost, Net: net})
	}

	slices.SortStableFunc(ranked, func(a, b ItemCostPerWear) int {
		return cmp.Or(cmp.Compare(b.Cost.Minor, a.Cost.Minor), cmp.Compare(a.Item.Name, b.Item.Name))
	})

	return ranked
}

type SummarizeWardrobeInput struct {
	Active   []Item
	Archived []Item
}

func SummarizeWardrobe(in SummarizeWardrobeInput) WardrobeStats {
	stats := WardrobeStats{TotalItems: len(in.Active)}
	spend := map[string]*CurrencySpend{}
	categories := map[string]*CategoryCount{}

	for _, item := range in.Active {
		stats.TotalWears += item.WearCount

		if net, ok := ItemNetCost(item); ok {
			s, ok := spend[net.Net.Currency]
			if !ok {
				s = &CurrencySpend{Total: Money{Currency: net.Net.Currency}}
				spend[net.Net.Currency] = s
			}
			s.Total.Minor += max(net.Net.Minor, 0)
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

	stats.Money = wardrobeMoney(slices.Concat(in.Active, in.Archived))

	for _, c := range categories {
		stats.Categories = append(stats.Categories, *c)
	}
	slices.SortFunc(stats.Categories, func(a, b CategoryCount) int { return cmp.Compare(a.Category, b.Category) })

	return stats
}

func wardrobeMoney(items []Item) []CurrencyMoney {
	byCurrency := map[string]*CurrencyMoney{}
	entry := func(currency string) *CurrencyMoney {
		m, ok := byCurrency[currency]
		if !ok {
			m = &CurrencyMoney{Currency: currency, Spent: Money{Currency: currency}, Recovered: Money{Currency: currency}}
			byCurrency[currency] = m
		}
		return m
	}
	for _, item := range items {
		if item.Price != nil {
			entry(item.Price.Currency).Spent.Minor += item.Price.Minor
		}
		for _, rc := range item.RepairCosts {
			entry(rc.Total.Currency).Spent.Minor += rc.Total.Minor
		}
		if a := item.Archive.Amount; a != nil {
			entry(a.Currency).Recovered.Minor += a.Minor
		}
	}

	var out []CurrencyMoney
	for _, m := range byCurrency {
		out = append(out, *m)
	}
	slices.SortFunc(out, func(a, b CurrencyMoney) int { return cmp.Compare(a.Currency, b.Currency) })
	return out
}
