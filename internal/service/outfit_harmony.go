package service

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/outfitformula"
)

const (
	HarmonySourcePhotos = "photos"
	HarmonySourceRules  = "rules"

	maxHarmonySwaps   = 2
	ruleOKPenalty     = 1
	ruleClashPenalty  = 3
	maxRatingPhotos   = 8
	maxHarmonyScore   = 10
	minSwatchedPieces = 2
)

type OutfitHarmony struct {
	Score   int             `json:"score"`
	Source  string          `json:"source"`
	Scheme  string          `json:"scheme,omitempty"`
	Reason  string          `json:"reason,omitempty"`
	Palette []HarmonyColour `json:"palette,omitempty"`
	Swaps   []HarmonySwap   `json:"swaps,omitempty"`
}

type HarmonyColour struct {
	ItemID uuid.UUID `json:"item_id"`
	Name   string    `json:"name"`
	Colour string    `json:"colour"`
	Swatch string    `json:"swatch,omitempty"`
}

type HarmonySwap struct {
	ItemID uuid.UUID `json:"item_id"`
	Name   string    `json:"name"`
	Hint   string    `json:"hint"`
}

func itemSwatch(item Item) string {
	return cmp.Or(item.ColorSwatch, colours.Match(item.Color))
}

func photoHarmony(h *ai.RatingHarmony, items []Item) *OutfitHarmony {
	if h == nil {
		return nil
	}
	byRef := func(ref ai.ItemRef) (Item, bool) {
		i := int(ref) - 1
		if i < 0 || i >= len(items) {
			return Item{}, false
		}
		return items[i], true
	}
	out := &OutfitHarmony{Score: h.Score, Source: HarmonySourcePhotos, Scheme: h.Scheme, Reason: h.Reason}
	seen := make(map[uuid.UUID]bool, len(h.Palette))
	for _, c := range h.Palette {
		item, ok := byRef(c.Ref)
		colour := strings.TrimSpace(c.Colour)
		if !ok || colour == "" || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		out.Palette = append(out.Palette, HarmonyColour{ItemID: item.ID, Name: item.Name, Colour: colour, Swatch: cmp.Or(colours.Match(colour), itemSwatch(item))})
	}
	for _, s := range h.Swaps {
		item, ok := byRef(s.Ref)
		hint := strings.TrimSpace(s.Hint)
		if !ok || hint == "" {
			continue
		}
		out.Swaps = append(out.Swaps, HarmonySwap{ItemID: item.ID, Name: item.Name, Hint: hint})
		if len(out.Swaps) == maxHarmonySwaps {
			break
		}
	}
	return out
}

func rulesHarmony(items []Item, levels outfitformula.Harmonies) *OutfitHarmony {
	var palette []HarmonyColour
	for _, item := range items {
		if swatch := itemSwatch(item); swatch != "" {
			palette = append(palette, HarmonyColour{ItemID: item.ID, Name: item.Name, Colour: swatch, Swatch: swatch})
		}
	}
	if len(palette) < minSwatchedPieces {
		return nil
	}
	score := maxHarmonyScore
	worst, worstLevel := [2]HarmonyColour{}, outfitformula.LevelGood
	for i, a := range palette {
		for _, b := range palette[i+1:] {
			level := levels.Level(a.Swatch, b.Swatch)
			switch level {
			case outfitformula.LevelOK:
				score -= ruleOKPenalty
			case outfitformula.LevelClash:
				score -= ruleClashPenalty
			}
			if level > worstLevel {
				worst, worstLevel = [2]HarmonyColour{a, b}, level
			}
		}
	}
	return &OutfitHarmony{Score: max(score, 0), Source: HarmonySourceRules, Reason: rulesReason(worst, worstLevel), Palette: palette}
}

func rulesReason(pair [2]HarmonyColour, level outfitformula.Level) string {
	a, b := pair[0], pair[1]
	switch level {
	case outfitformula.LevelClash:
		return fmt.Sprintf("%s and %s tend to clash (%s, %s).", a.Swatch, strings.ToLower(b.Swatch), a.Name, b.Name)
	case outfitformula.LevelOK:
		return fmt.Sprintf("%s with %s is an OK pairing rather than a strong one (%s, %s).", a.Swatch, strings.ToLower(b.Swatch), a.Name, b.Name)
	default:
		return "Every colour pair works together."
	}
}

func (s *OutfitService) colourHarmonies(ctx context.Context) outfitformula.Harmonies {
	if s.colourOverrides == nil {
		return outfitformula.EffectiveHarmonies(nil)
	}
	overrides, err := s.colourOverrides.ListColourOverrides(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to list colour overrides for rating, using defaults", "error", err)
		return outfitformula.EffectiveHarmonies(nil)
	}
	return outfitformula.EffectiveHarmonies(FormulaOverrides(overrides))
}

func (s *OutfitService) WithColourOverrides(overrides ColourOverrideStore) *OutfitService {
	s.colourOverrides = overrides
	return s
}
