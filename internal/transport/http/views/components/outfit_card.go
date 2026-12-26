package components

import (
	"fmt"
	"slices"
	"strings"


	"gothreads/internal/service"
)

const (
	outfitCardMaxMoves = 4
	outfitCardMaxLevel = 10
	outfitCardNone     = "—"
	outfitCardUnknown  = "?"
)

type OutfitCardInput struct {
	Outfit service.Outfit
	Public bool
}

type outfitCardStat struct {
	Label string
	Value string
}

type outfitCardAttribute struct {
	Glyph string
	Label string
	Class string
}

func outfitCardFormality(in OutfitCardInput) string {
	if in.Public {
		return ""
	}
	return dominantFormality(in.Outfit.Items)
}

func outfitCardFrameClass(formality string) string {
	switch formality {
	case "casual":
		return "bg-highlight text-ink"
	case "smart_casual":
		return "bg-primary text-ink"
	case "smart":
		return "bg-secondary text-ink"
	case "formal":
		return "bg-info text-ink"
	default:
		return "bg-surface text-foreground"
	}
}

func outfitCardAttributeFor(formality string) (outfitCardAttribute, bool) {
	const badge = "border-border text-ink grid h-8 w-8 shrink-0 place-items-center rounded-full border-2 text-base shadow-sm"
	glyphs := map[string]string{"casual": "👕", "smart_casual": "👔", "smart": "🧥", "formal": "🎩"}
	glyph, ok := glyphs[formality]
	if !ok {
		return outfitCardAttribute{}, false
	}
	bg := strings.Fields(outfitCardFrameClass(formality))[0]
	return outfitCardAttribute{
		Glyph: glyph,
		Label: fmt.Sprintf("%s attribute", service.FormalityLabel(formality)),
		Class: fmt.Sprintf("%s %s", bg, badge),
	}, true
}

func outfitCardStars(rating *int) []bool {
	stars := make([]bool, outfitCardMaxLevel)
	if rating == nil {
		return stars
	}
	for i := range min(max(*rating, 0), outfitCardMaxLevel) {
		stars[i] = true
	}
	return stars
}

func outfitCardStarClass(filled bool) string {
	if filled {
		return "bg-primary text-ink border-border grid h-5 w-5 place-items-center rounded-full border-2 text-2xs leading-none"
	}
	return "border-border block h-5 w-5 rounded-full border-2 border-dashed opacity-40"
}

func outfitCardLevelLabel(rating *int) string {
	if rating == nil {
		return "Not rated"
	}
	return fmt.Sprintf("Level %d of %d", *rating, outfitCardMaxLevel)
}

func outfitCardScore(score *int) string {
	if score == nil {
		return outfitCardUnknown
	}
	return fmt.Sprintf("%d", *score)
}

func outfitCardFlavour(in OutfitCardInput) string {
	if in.Public {
		return ""
	}
	return strings.TrimSpace(in.Outfit.AIRatingFeedback)
}

func outfitCardFoil(in OutfitCardInput) bool {
	return in.Outfit.Favourite && !in.Public
}

func outfitCardWorn(o service.Outfit) string {
	return fmt.Sprintf("%d×", o.WornCount)
}

func outfitCardPerWear(o service.Outfit) string {
	if o.WornCount == 0 {
		return fmt.Sprintf("%s/wear", outfitCardNone)
	}
	return fmt.Sprintf("%s/wear", OutfitPerWear(service.SummarizeOutfitCost(o.Items)))
}

func outfitCardPublicStats(o service.Outfit) []outfitCardStat {
	return []outfitCardStat{
		{Label: "Pieces", Value: fmt.Sprintf("%d", len(o.Items))},
		{Label: "Colours", Value: countOrNone(distinct(o.Items, ItemSwatch))},
		{Label: "Brands", Value: countOrNone(distinct(o.Items, func(i service.Item) string { return strings.TrimSpace(i.Brand) }))},
	}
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
	formality := ""
	if f := outfitCardFormality(in); f != "" {
		formality = service.FormalityLabel(f)
		parts = append(parts, formality)
	}
	if !in.Public {
		if len(in.Outfit.Seasons) > 0 {
			labels := make([]string, len(in.Outfit.Seasons))
			for i, s := range in.Outfit.Seasons {
				labels[i] = service.SeasonLabel(s)
			}
			parts = append(parts, strings.Join(labels, "·"))
		}
		if o := topOccasion(in.Outfit.Occasions); o != "" && !strings.EqualFold(o, formality) {
			parts = append(parts, o)
		}
	}
	if len(parts) == 0 {
		if swatch := dominant(in.Outfit.Items, ItemSwatch); swatch != "" {
			parts = append(parts, fmt.Sprintf("%s type", swatch))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("[%s]", strings.Join(parts, " / "))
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
