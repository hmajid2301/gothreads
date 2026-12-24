package service

import (
	"cmp"
	"slices"
	"time"
)

type ReasonCount struct {
	Value string
	Label string
	Count int
}

type CategoryKept struct {
	Category string
	AvgDays  int
	Count    int
}

type LeavingSummary struct {
	Count      int
	Recovered  []Money
	ByDest     []ReasonCount
	ByWhy      []ReasonCount
	KeptDays   []CategoryKept
	AvgWears   float64
	LeftUnworn int
	Recent     []LeftItem
}

type LeftItem struct {
	Item    Item
	Net     *NetCost
	PerWear *Money
}

var wardrobeCategoryOrder = []string{"Outerwear", "Tops", "Bottoms", "Dresses", "Shoes", "Accessories"}

const (
	hoursPerDay   = 24
	leavingRecent = 5
)

func Leaving(archived []Item, since time.Time) *LeavingSummary {
	var left []Item
	for _, item := range archived {
		if item.Archive.LeftOn != nil && !item.Archive.LeftOn.Before(since) {
			left = append(left, item)
		}
	}
	if len(left) == 0 {
		return nil
	}

	out := &LeavingSummary{Count: len(left)}
	recovered := map[string]int64{}
	dests := map[string]int{}
	whys := map[string]int{}
	type kept struct{ days, count int }
	byCategory := map[string]*kept{}
	wears := 0
	for _, item := range left {
		if a := item.Archive.Amount; a != nil {
			recovered[a.Currency] += a.Minor
		}
		dests[cmp.Or(item.Archive.Destination, ArchiveNone)]++
		whys[cmp.Or(item.Archive.Why, ArchiveNone)]++
		wears += item.WearCount
		if item.WearCount == 0 {
			out.LeftUnworn++
		}
		k := byCategory[item.Category]
		if k == nil {
			k = &kept{}
			byCategory[item.Category] = k
		}
		k.days += keptDays(item)
		k.count++
	}

	for currency, minor := range recovered {
		out.Recovered = append(out.Recovered, Money{Minor: minor, Currency: currency})
	}
	slices.SortFunc(out.Recovered, func(a, b Money) int {
		return cmp.Or(cmp.Compare(b.Minor, a.Minor), cmp.Compare(a.Currency, b.Currency))
	})
	out.Recent = recentLeft(left)
	out.ByDest = reasonCounts(ArchiveDestinations, dests, "No destination")
	out.ByWhy = reasonCounts(ArchiveWhys, whys, "No reason given")
	out.AvgWears = float64(wears) / float64(len(left))

	categories := make([]string, 0, len(byCategory))
	for category := range byCategory {
		categories = append(categories, category)
	}
	slices.SortFunc(categories, func(a, b string) int {
		return cmp.Or(cmp.Compare(categoryRank(a), categoryRank(b)), cmp.Compare(a, b))
	})
	for _, category := range categories {
		k := byCategory[category]
		out.KeptDays = append(out.KeptDays, CategoryKept{Category: category, AvgDays: k.days / k.count, Count: k.count})
	}
	return out
}

func recentLeft(left []Item) []LeftItem {
	sorted := slices.Clone(left)
	slices.SortStableFunc(sorted, func(a, b Item) int {
		return cmp.Or(b.Archive.LeftOn.Compare(*a.Archive.LeftOn), cmp.Compare(a.Name, b.Name))
	})
	sorted = sorted[:min(len(sorted), leavingRecent)]
	out := make([]LeftItem, len(sorted))
	for i, item := range sorted {
		out[i] = LeftItem{Item: item}
		if net, ok := ItemNetCost(item); ok {
			out[i].Net = &net
			if perWear, ok := net.PerWear(item.WearCount); ok {
				out[i].PerWear = &perWear
			}
		}
	}
	return out
}

func keptDays(item Item) int {
	from := dateOnly(item.CreatedAt)
	if item.AcquiredOn != nil {
		from = dateOnly(*item.AcquiredOn)
	}
	days := int(dateOnly(*item.Archive.LeftOn).Sub(from).Hours() / hoursPerDay)
	return max(days, 0)
}

func categoryRank(category string) int {
	if i := slices.Index(wardrobeCategoryOrder, category); i >= 0 {
		return i
	}
	return len(wardrobeCategoryOrder)
}

func reasonCounts(options []ArchiveOption, counts map[string]int, noneLabel string) []ReasonCount {
	out := make([]ReasonCount, 0, len(counts))
	for _, o := range append(slices.Clone(options), ArchiveOption{Value: ArchiveNone, Label: noneLabel}) {
		if n := counts[o.Value]; n > 0 {
			out = append(out, ReasonCount{Value: o.Value, Label: o.Label, Count: n})
		}
	}
	slices.SortStableFunc(out, func(a, b ReasonCount) int { return cmp.Compare(b.Count, a.Count) })
	return out
}
