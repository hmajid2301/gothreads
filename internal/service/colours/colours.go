package colours

import (
	"fmt"
	"regexp"
	"slices"
)

var Swatches = []string{
	"Beige", "Black", "Blue", "Brown", "Burgundy", "Green", "Grey", "Light blue", "Navy",
	"Orange", "Pattern", "Pink", "Purple", "Red", "Stripes", "White", "Yellow",
}

type rule struct {
	swatch string
	tier   int
	words  string
}

// Keep in step with the backfill in migration 20261222000003_item_color_swatch.sql.
// Lower tiers win; within a tier the keyword nearest the start wins.
var rules = []rule{
	{swatch: "Stripes", tier: 0, words: `stripe[sd]?|pinstripe[sd]?|breton`},
	{swatch: "Pattern", tier: 0, words: `pattern(ed)?|print(ed)?|floral|check(ed)?|plaid|tartan|camo(uflage)?|paisley|polka|dot(s|ted)?|multi[ -]?colou?r(ed)?|leopard|houndstooth|gingham|argyle|tie[ -]?dye`},
	{swatch: "Light blue", tier: 1, words: `(light|pale|sky|baby|powder|ice)[ -]?blue|cornflower`},
	{swatch: "Navy", tier: 1, words: `navy|dark[ -]?blue|midnight`},
	{swatch: "Burgundy", tier: 1, words: `burgundy|maroon|wine|oxblood|claret|bordeaux|merlot`},
	{swatch: "Beige", tier: 2, words: `beige|ecru|stone|sand|cream|oatmeal|khaki|taupe|nude`},
	{swatch: "Black", tier: 2, words: `black|jet|onyx`},
	{swatch: "Blue", tier: 2, words: `blue|indigo|denim|cobalt|teal|turquoise`},
	{swatch: "Brown", tier: 2, words: `brown|camel|tan|chocolate|coffee|mocha|cognac|chestnut|tobacco|walnut`},
	{swatch: "Green", tier: 2, words: `green|olive|sage|mint|emerald|lime|moss`},
	{swatch: "Grey", tier: 2, words: `gr[ae]y|charcoal|slate|silver|graphite|marl`},
	{swatch: "Orange", tier: 2, words: `orange|rust|terracotta|coral|peach|amber|copper`},
	{swatch: "Pink", tier: 2, words: `pink|blush|rose|fuchsia|magenta|salmon`},
	{swatch: "Purple", tier: 2, words: `purple|lilac|lavender|violet|plum|mauve|aubergine`},
	{swatch: "Red", tier: 2, words: `red|scarlet|crimson|cherry|ruby|brick`},
	{swatch: "White", tier: 2, words: `white|ivory|snow|chalk`},
	{swatch: "Yellow", tier: 2, words: `yellow|mustard|lemon|gold(en)?|ochre`},
}

var patterns = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(rules))
	for i, r := range rules {
		out[i] = regexp.MustCompile(fmt.Sprintf(`(?i)\b(?:%s)\b`, r.words))
	}
	return out
}()

func Match(text string) string {
	best, bestTier, bestPos := "", len(rules), len(text)+1
	for i, r := range rules {
		loc := patterns[i].FindStringIndex(text)
		if loc == nil {
			continue
		}
		if r.tier < bestTier || (r.tier == bestTier && loc[0] < bestPos) {
			best, bestTier, bestPos = r.swatch, r.tier, loc[0]
		}
	}
	return best
}

func MatchSolid(text string) string {
	best, bestTier, bestPos := "", len(rules), len(text)+1
	for i, r := range rules {
		if r.swatch == "Stripes" || r.swatch == "Pattern" {
			continue
		}
		loc := patterns[i].FindStringIndex(text)
		if loc == nil {
			continue
		}
		if r.tier < bestTier || (r.tier == bestTier && loc[0] < bestPos) {
			best, bestTier, bestPos = r.swatch, r.tier, loc[0]
		}
	}
	return best
}

func Valid(name string) bool {
	return slices.Contains(Swatches, name)
}

func Ordered(names []string) []string {
	var out []string
	for _, s := range Swatches {
		if slices.Contains(names, s) {
			out = append(out, s)
		}
	}
	return out
}
