package service

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/formality"
)

type TasteCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type TasteFacts struct {
	SwappedOutItems       []TasteCount `json:"swapped_out_items,omitempty"`
	SwappedOutColours     []TasteCount `json:"swapped_out_colours,omitempty"`
	SwappedOutFormalities []TasteCount `json:"swapped_out_formalities,omitempty"`
	SkippedOutfits        []TasteCount `json:"skipped_outfits,omitempty"`
	BestRatedOutfits      []TasteCount `json:"best_rated_outfits,omitempty"`
	DuelWinners           []TasteCount `json:"duel_winners,omitempty"`
	ColourLeanings        []TasteCount `json:"colour_leanings,omitempty"`
	FormalityLeanings     []TasteCount `json:"formality_leanings,omitempty"`
}

type TasteSignalRow struct {
	Kind      string
	ItemID    uuid.UUID
	OutfitID  uuid.UUID
	Weight    int
	CreatedAt time.Time
}

type TasteItem struct {
	ID        uuid.UUID
	Name      string
	Colour    string
	Formality string
}

type TasteOutfit struct {
	ID      uuid.UUID
	Name    string
	ItemIDs []uuid.UUID
}

type TasteSignalData struct {
	Signals []TasteSignalRow
	Items   map[uuid.UUID]TasteItem
	Outfits map[uuid.UUID]TasteOutfit
}

const (
	tasteListLimit      = 5
	tasteLeaningLimit   = 4
	tasteMinSwaps       = 2
	tasteMinSkips       = 3
	tasteMinGoodRating  = 7
	tasteMinLeaning     = 3
	tasteRatingMidpoint = 5
	tasteUntitledOutfit = "Untitled outfit"
)

type tasteTally map[string]int

func (t tasteTally) top(limit, minimum int) []TasteCount {
	out := make([]TasteCount, 0, len(t))
	for label, n := range t {
		if n >= minimum {
			out = append(out, TasteCount{Label: label, Count: n})
		}
	}
	return topCounts(out, limit)
}

type outfitTally map[uuid.UUID]int

func (t outfitTally) top(outfits map[uuid.UUID]TasteOutfit, limit, minimum int) []TasteCount {
	out := make([]TasteCount, 0, len(t))
	for id, n := range t {
		if n >= minimum {
			out = append(out, TasteCount{Label: outfitLabel(outfits[id]), Count: n})
		}
	}
	return topCounts(out, limit)
}

func topCounts(out []TasteCount, limit int) []TasteCount {
	slices.SortFunc(out, func(a, b TasteCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Label, b.Label))
	})
	return nilIfEmpty(out[:min(len(out), limit)])
}

func (t tasteTally) leanings() []TasteCount {
	out := make([]TasteCount, 0, len(t))
	for label, n := range t {
		if abs(n) >= tasteMinLeaning {
			out = append(out, TasteCount{Label: label, Count: n})
		}
	}
	slices.SortFunc(out, func(a, b TasteCount) int {
		return cmp.Or(cmp.Compare(abs(b.Count), abs(a.Count)), cmp.Compare(a.Label, b.Label))
	})
	return nilIfEmpty(out[:min(len(out), tasteLeaningLimit)])
}

func AggregateTaste(data TasteSignalData) TasteFacts {
	swappedItems, swappedColours, swappedFormalities := tasteTally{}, tasteTally{}, tasteTally{}
	skipped, duelWins := outfitTally{}, outfitTally{}
	colourLean, formalityLean := tasteTally{}, tasteTally{}
	latestRating := map[uuid.UUID]TasteSignalRow{}

	leanItem := func(item TasteItem, delta int) {
		if item.Colour != "" {
			colourLean[item.Colour] += delta
		}
		if label := formality.Label(item.Formality); label != "" {
			formalityLean[label] += delta
		}
	}
	leanOutfit := func(outfit TasteOutfit, delta int) {
		colours, formalities := map[string]bool{}, map[string]bool{}
		for _, id := range outfit.ItemIDs {
			item, ok := data.Items[id]
			if !ok {
				continue
			}
			if item.Colour != "" && !colours[item.Colour] {
				colours[item.Colour] = true
				colourLean[item.Colour] += delta
			}
			if label := formality.Label(item.Formality); label != "" && !formalities[label] {
				formalities[label] = true
				formalityLean[label] += delta
			}
		}
	}

	for _, sig := range data.Signals {
		item, hasItem := data.Items[sig.ItemID]
		outfit, hasOutfit := data.Outfits[sig.OutfitID]
		switch sig.Kind {
		case TasteSwapOut:
			if !hasItem {
				continue
			}
			swappedItems[item.Name]++
			if item.Colour != "" {
				swappedColours[item.Colour]++
			}
			if label := formality.Label(item.Formality); label != "" {
				swappedFormalities[label]++
			}
			leanItem(item, -sig.Weight)
		case TasteSwapIn:
			if hasItem {
				leanItem(item, sig.Weight)
			}
		case TasteRating:
			if hasOutfit {
				latestRating[outfit.ID] = sig
			}
		case TasteSkipSuggestion, TasteDuelLoss, TasteReroll:
			if !hasOutfit {
				continue
			}
			if sig.Kind == TasteSkipSuggestion {
				skipped[outfit.ID]++
			}
			leanOutfit(outfit, -sig.Weight)
		case TastePickSuggestion, TasteDuelWin:
			if !hasOutfit {
				continue
			}
			if sig.Kind == TasteDuelWin {
				duelWins[outfit.ID]++
			}
			leanOutfit(outfit, sig.Weight)
		}
	}

	rated := outfitTally{}
	for id, sig := range latestRating {
		rated[id] = sig.Weight + tasteRatingMidpoint
		leanOutfit(data.Outfits[id], sig.Weight)
	}

	return TasteFacts{
		SwappedOutItems:       swappedItems.top(tasteListLimit, tasteMinSwaps),
		SwappedOutColours:     swappedColours.top(tasteListLimit, tasteMinSwaps),
		SwappedOutFormalities: swappedFormalities.top(tasteListLimit, tasteMinSwaps),
		SkippedOutfits:        skipped.top(data.Outfits, tasteListLimit, tasteMinSkips),
		BestRatedOutfits:      rated.top(data.Outfits, tasteListLimit, tasteMinGoodRating),
		DuelWinners:           duelWins.top(data.Outfits, tasteListLimit, 1),
		ColourLeanings:        colourLean.leanings(),
		FormalityLeanings:     formalityLean.leanings(),
	}
}

func outfitLabel(o TasteOutfit) string {
	return cmp.Or(strings.TrimSpace(o.Name), tasteUntitledOutfit)
}

func (f TasteFacts) Empty() bool {
	return len(f.Lines()) == 0
}

func (f TasteFacts) Lines() []string {
	var lines []string
	add := func(prefix string, counts []TasteCount, format func(TasteCount) string) {
		if len(counts) == 0 {
			return
		}
		parts := make([]string, len(counts))
		for i, c := range counts {
			parts[i] = fmt.Sprintf("%s (%s)", c.Label, format(c))
		}
		lines = append(lines, fmt.Sprintf("%s: %s", prefix, strings.Join(parts, ", ")))
	}
	times := func(c TasteCount) string { return fmt.Sprintf("%d times", c.Count) }
	signed := func(c TasteCount) string { return fmt.Sprintf("%+d", c.Count) }

	add("Pieces swapped out of planned outfits most", f.SwappedOutItems, times)
	add("Colours swapped out most", f.SwappedOutColours, times)
	add("Formality swapped out most", f.SwappedOutFormalities, times)
	add("Suggested outfits skipped 3 or more times", f.SkippedOutfits, times)
	add("Best-rated outfits", f.BestRatedOutfits, func(c TasteCount) string { return fmt.Sprintf("%d/10", c.Count) })
	add("Outfits that won head-to-head picks", f.DuelWinners, func(c TasteCount) string { return fmt.Sprintf("%d wins", c.Count) })
	for _, lean := range []struct {
		noun   string
		counts []TasteCount
	}{{"Colours", f.ColourLeanings}, {"Formality", f.FormalityLeanings}} {
		towards, away := splitLeanings(lean.counts)
		add(fmt.Sprintf("%s leaned towards", lean.noun), towards, signed)
		add(fmt.Sprintf("%s leaned away from", lean.noun), away, signed)
	}
	return lines
}

func splitLeanings(counts []TasteCount) (towards, away []TasteCount) {
	for _, c := range counts {
		if c.Count > 0 {
			towards = append(towards, c)
		} else {
			away = append(away, c)
		}
	}
	return towards, away
}

func nilIfEmpty(counts []TasteCount) []TasteCount {
	if len(counts) == 0 {
		return nil
	}
	return counts
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
