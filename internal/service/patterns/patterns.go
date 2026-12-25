package patterns

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gothreads/internal/service/colours"
)

// Values must stay in step with the CHECK list in migration *_item_pattern.sql.
var Values = []string{
	"none", "stripes", "pinstripe", "check", "gingham", "houndstooth", "herringbone",
	"polka_dot", "floral", "camo", "leopard", "paisley", "knit", "other",
}

var labels = map[string]string{
	"none":        "None",
	"stripes":     "Stripes",
	"pinstripe":   "Pinstripe",
	"check":       "Check",
	"gingham":     "Gingham",
	"houndstooth": "Houndstooth",
	"herringbone": "Herringbone",
	"polka_dot":   "Polka dot",
	"floral":      "Floral",
	"camo":        "Camo",
	"leopard":     "Leopard",
	"paisley":     "Paisley",
	"knit":        "Knit",
	"other":       "Other pattern",
}

func Label(v string) string {
	return labels[v]
}

func Valid(v string) bool {
	return slices.Contains(Values, v)
}

func Ordered(names []string) []string {
	var out []string
	for _, v := range Values {
		if slices.Contains(names, v) {
			out = append(out, v)
		}
	}
	return out
}

type rule struct {
	value string
	words string
}

// Keep in step with the backfill in migration *_item_pattern.sql.
// Order encodes priority for ties; nearest match start wins first.
var rules = []rule{
	{value: "pinstripe", words: `pinstripe[sd]?`},
	{value: "stripes", words: `stripe[sd]?|breton`},
	{value: "houndstooth", words: `houndstooth|dogtooth`},
	{value: "herringbone", words: `herringbone`},
	{value: "gingham", words: `gingham`},
	{value: "check", words: `check(ed)?|plaid|tartan`},
	{value: "polka_dot", words: `polka[ -]?dot|dot(s|ted)?`},
	{value: "floral", words: `floral`},
	{value: "camo", words: `camo(uflage)?`},
	{value: "leopard", words: `leopard`},
	{value: "paisley", words: `paisley`},
	{value: "knit", words: `cable[ -]?knit|ribbed?|chunky[ -]?knit`},
}

const otherWords = `pattern(ed)?|print(ed)?|multi[ -]?colou?r(ed)?|tie[ -]?dye|argyle`

var compiled = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(rules))
	for i, r := range rules {
		out[i] = regexp.MustCompile(fmt.Sprintf(`(?i)\b(?:%s)\b`, r.words))
	}
	return out
}()

var otherPattern = regexp.MustCompile(fmt.Sprintf(`(?i)\b(?:%s)\b`, otherWords))

func Match(text string) string {
	best, bestPos := "", len(text)+1
	for i, r := range rules {
		loc := compiled[i].FindStringIndex(text)
		if loc == nil {
			continue
		}
		if loc[0] < bestPos {
			best, bestPos = r.value, loc[0]
		}
	}
	if best != "" {
		return best
	}
	if otherPattern.FindStringIndex(text) != nil {
		return "other"
	}
	return ""
}

func FromText(color, name string) string {
	if v := Match(color); v != "" {
		return v
	}
	return Match(name)
}

func BaseColour(swatch, color string) string {
	if swatch != "" && swatch != "Pattern" && swatch != "Stripes" {
		return swatch
	}
	return colours.MatchSolid(color)
}

var aliases = func() map[string]string {
	out := make(map[string]string, len(labels)*2)
	for v, l := range labels {
		out[keyOf(v)] = v
		out[keyOf(l)] = v
	}
	return out
}()

func keyOf(raw string) string {
	key := strings.ToLower(strings.TrimSpace(raw))
	return strings.Join(strings.FieldsFunc(key, func(r rune) bool {
		return r == ' ' || r == '-' || r == '_'
	}), "_")
}

func Parse(raw string) (string, bool) {
	v, ok := aliases[keyOf(raw)]
	return v, ok
}
