package components

import (
	"fmt"
	"slices"
	"strings"

	"gothreads/internal/service"
)

const (
	outfitCardMaxMoves = 4
	outfitCardNone     = "—"
)

type OutfitCardInput struct {
	Outfit service.Outfit
	Public bool
}

type outfitCardStat struct {
	Label string
	Value string
}

var outfitCardStatClasses = []string{
	"bg-highlight text-ink border-border rounded-xl border-2 px-3 py-2",
	"bg-secondary text-ink border-border rounded-xl border-2 px-3 py-2",
	"bg-info text-ink border-border rounded-xl border-2 px-3 py-2",
	"bg-accent text-ink border-border rounded-xl border-2 px-3 py-2",
}

func outfitCardStatClass(i int) string {
	return outfitCardStatClasses[i%len(outfitCardStatClasses)]
}

func outfitCardStatCols(in OutfitCardInput) string {
	if in.Public {
		return "grid-cols-3"
	}
	return "grid-cols-2"
}

func outfitCardStats(in OutfitCardInput) []outfitCardStat {
	o := in.Outfit
	stats := []outfitCardStat{{Label: "Pieces", Value: fmt.Sprintf("%d", len(o.Items))}}
	if in.Public {
		return append(stats,
			outfitCardStat{Label: "Colours", Value: countOrNone(distinct(o.Items, ItemSwatch))},
			outfitCardStat{Label: "Brands", Value: countOrNone(distinct(o.Items, func(i service.Item) string { return strings.TrimSpace(i.Brand) }))},
		)
	}
	worn, last := outfitCardNone, outfitCardNone
	if o.WornCount > 0 {
		worn = fmt.Sprintf("%d×", o.WornCount)
	}
	if !o.LastWorn.IsZero() {
		last = o.LastWorn.Format("2 Jan 2006")
	}
	return append(stats,
		outfitCardStat{Label: "Worn", Value: worn},
		outfitCardStat{Label: "Last worn", Value: last},
		outfitCardStat{Label: "Per wear", Value: outfitCardPerWear(o)},
	)
}

func outfitCardPerWear(o service.Outfit) string {
	if o.WornCount == 0 {
		return outfitCardNone
	}
	return OutfitPerWear(service.SummarizeOutfitCost(o.Items))
}

func outfitCardHero(o service.Outfit) string {
	if o.Cover != "" {
		return o.Cover
	}
	if len(o.Photos) > 0 {
		return o.Photos[0].ImageURL
	}
	return ""
}

func OutfitPerWear(cost service.OutfitCost) string {
	var parts []string
	for _, t := range cost.Totals {
		if t.HasPerWear {
			parts = append(parts, MoneyPerWear(t.PerWear))
		}
	}
	if len(parts) == 0 {
		return outfitCardNone
	}
	return strings.Join(parts, " + ")
}

func countOrNone(n int) string {
	if n == 0 {
		return outfitCardNone
	}
	return fmt.Sprintf("%d", n)
}

func distinct(items []service.Item, key func(service.Item) string) int {
	seen := map[string]bool{}
	for _, item := range items {
		if k := key(item); k != "" {
			seen[strings.ToLower(k)] = true
		}
	}
	return len(seen)
}

func outfitCardType(in OutfitCardInput) string {
	var parts []string
	if !in.Public {
		if f := dominantFormality(in.Outfit.Items); f != "" {
			parts = append(parts, service.FormalityLabel(f))
		}
		if len(in.Outfit.Seasons) > 0 {
			labels := make([]string, len(in.Outfit.Seasons))
			for i, s := range in.Outfit.Seasons {
				labels[i] = service.SeasonLabel(s)
			}
			parts = append(parts, strings.Join(labels, "/"))
		}
		if o := topOccasion(in.Outfit.Occasions); o != "" {
			parts = append(parts, o)
		}
	}
	if len(parts) == 0 {
		if swatch := dominant(in.Outfit.Items, ItemSwatch); swatch != "" {
			parts = append(parts, fmt.Sprintf("%s type", swatch))
		}
	}
	return strings.ToUpper(strings.Join(parts, " · "))
}

func dominantFormality(items []service.Item) string {
	counts := map[string]int{}
	for _, item := range items {
		if item.Formality != "" {
			counts[item.Formality]++
		}
	}
	best := ""
	for _, f := range service.Formalities {
		if counts[f.Value] > counts[best] {
			best = f.Value
		}
	}
	return best
}

func dominant(items []service.Item, key func(service.Item) string) string {
	counts := map[string]int{}
	best := ""
	for _, item := range items {
		k := key(item)
		if k == "" {
			continue
		}
		counts[k]++
		if counts[k] > counts[best] {
			best = k
		}
	}
	return best
}

func topOccasion(counts []service.OccasionCount) string {
	if len(counts) == 0 {
		return ""
	}
	top := slices.MaxFunc(counts, func(a, b service.OccasionCount) int {
		if a.Count != b.Count {
			return a.Count - b.Count
		}
		return strings.Compare(b.Occasion.Name, a.Occasion.Name)
	})
	return top.Occasion.Name
}

func outfitCardMoves(items []service.Item) ([]service.Item, int) {
	ordered := previewItems(items)
	if len(ordered) < len(items) {
		for _, item := range items {
			if _, core := service.PreviewSlot(item); !core {
				ordered = append(ordered, item)
			}
		}
	}
	if len(ordered) <= outfitCardMaxMoves {
		return ordered, 0
	}
	return ordered[:outfitCardMaxMoves], len(ordered) - outfitCardMaxMoves
}
