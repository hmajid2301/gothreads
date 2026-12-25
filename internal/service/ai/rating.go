package ai

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const rateOutfitPrompt = `Rate this outfit combination on a scale of 0-10:

ITEMS:
%s

Consider:
- Color coordination and harmony
- Style consistency (formal/casual mix)
- Seasonal appropriateness
- Overall aesthetic balance
%s
Respond ONLY with JSON matching this schema:
%s

Provide 2-3 strengths and 2-3 improvements. Score should be 0-10.`

const harmonyRubric = `
COLOUR HARMONY: judge it from the photos and put it in "harmony". Harmony depends on context and taste, so phrase findings as guidance ("tends to"), not rules.
1. Name each item's dominant colour. Black, white, grey, navy, beige, cream, denim and brown are neutrals.
2. Ignore neutrals when classifying the scheme.
3. Classify the non-neutral hues as one of: neutral, monochrome, analogous (within 30 degrees), complementary (about 180 degrees), split_complementary, triadic, none (clashing or no scheme).
4. Judge value contrast (the light/dark spread) and chroma balance. At most one loud colour reads as calm.
5. Score harmony 0-10: neutral or monochrome with good value contrast earns 7 or more; two or more competing saturated hues with no scheme earn 4 or less.
6. Give at most 2 swap hints, each naming one item to change.
Refer to items by their number from the ITEMS list ("ref": 1 means #1). Items marked "no photo" have no picture; judge them from their text.

PHOTOS (in order):%s
`

var HarmonySchemes = []string{"neutral", "monochrome", "analogous", "complementary", "split_complementary", "triadic", "none"}

type RatingHarmony struct {
	Score   int             `json:"score"`
	Scheme  string          `json:"scheme"`
	Palette []HarmonyColour `json:"palette"`
	Reason  string          `json:"reason"`
	Swaps   []HarmonySwap   `json:"swaps"`
}

type HarmonyColour struct {
	Ref    ItemRef `json:"ref"`
	Colour string  `json:"colour"`
}

type HarmonySwap struct {
	Ref  ItemRef `json:"ref"`
	Hint string  `json:"hint"`
}

// ItemRef accepts 2, "2" and "#2" because vision models don't reliably keep to the schema type.
type ItemRef int

func (r *ItemRef) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("failed to decode item ref: %w", err)
	}
	*r = 0
	switch v := raw.(type) {
	case float64:
		*r = ItemRef(v)
	case string:
		if n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(v), "#")); err == nil {
			*r = ItemRef(n)
		}
	}
	return nil
}

type plainOutfitRating struct {
	Score        int      `json:"score"`
	Feedback     string   `json:"feedback"`
	Strengths    []string `json:"strengths"`
	Improvements []string `json:"improvements"`
}

type visionOutfitRating struct {
	Score        int           `json:"score"`
	Feedback     string        `json:"feedback"`
	Strengths    []string      `json:"strengths"`
	Improvements []string      `json:"improvements"`
	Harmony      RatingHarmony `json:"harmony"`
}

func rateOutfitRequestPrompt(in RateOutfitInput) string {
	withPhoto := make(map[int]bool, len(in.Photos))
	var labels strings.Builder
	for i, photo := range in.Photos {
		withPhoto[photo.ItemRef] = true
		fmt.Fprintf(&labels, "\n%d. %s", i+1, photo.Label)
	}
	var items strings.Builder
	for i, item := range in.Items {
		fmt.Fprintf(&items, "- #%d %s (%s, %s)", i+1, item.Name, item.Category, item.Color)
		if len(in.Photos) > 0 && !withPhoto[i+1] {
			items.WriteString(" — no photo")
		}
		items.WriteString("\n")
	}
	if len(in.Photos) == 0 {
		return fmt.Sprintf(rateOutfitPrompt, items.String(), "", schemaString(plainOutfitRating{}))
	}
	return fmt.Sprintf(rateOutfitPrompt, items.String(), fmt.Sprintf(harmonyRubric, labels.String()), schemaString(visionOutfitRating{}))
}

func parseRatingHarmony(raw json.RawMessage) *RatingHarmony {
	var h RatingHarmony
	wire := struct {
		*RatingHarmony
		Score *float64 `json:"score"`
	}{RatingHarmony: &h}
	if len(raw) == 0 || json.Unmarshal(raw, &wire) != nil || wire.Score == nil {
		return nil
	}
	h.Score = min(max(int(math.Round(*wire.Score)), 0), 10)
	h.Scheme = strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(strings.TrimSpace(h.Scheme)))
	if !slices.Contains(HarmonySchemes, h.Scheme) {
		h.Scheme = "none"
	}
	h.Reason = strings.TrimSpace(h.Reason)
	return &h
}
