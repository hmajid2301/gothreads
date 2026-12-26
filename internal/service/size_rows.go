package service

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	sizeChoiceWindow      = 7
	sizeChoiceShowAllMax  = 9
	confidentSizeMinItems = 3
	confidentSizeSharePct = 60
	defaultTailoredCut    = "R"
	minWaist, maxWaist    = 24, 48
	minLeg, maxLeg        = 26, 38
)

var TailoredCuts = []string{"S", "R", "L"}

type SizeRowQuery struct {
	Category string
	System   SizeSystem
}

type SizeSuggestion struct {
	Size      Size
	Count     int
	Total     int
	Confident bool
}

type SizeRow struct {
	Key        string
	Label      string
	Detail     string
	Noun       string
	NounOne    string
	Category   string
	System     SizeSystem
	Saved      *Size
	Suggestion *SizeSuggestion
	Exceptions []MySize
}

type sizeRowDef struct {
	key, label, detail string
	noun, nounOne      string
	category           string
	system             SizeSystem
	fallback           string
}

var sizeRowDefs = []sizeRowDef{
	{key: "tops", label: "Tops", detail: "tees, knits", noun: "tops", nounOne: "top", category: "Tops", system: SizeLetter, fallback: "M"},
	{key: "shirts", label: "Shirts", detail: "chest size", noun: "shirts", nounOne: "shirt", category: "Tops", system: SizeChest, fallback: "40"},
	{key: "bottoms", label: "Jeans & trousers", detail: "waist / leg", noun: "jeans & trousers", nounOne: "pair of jeans or trousers", category: "Bottoms", system: SizeWaistLeg, fallback: "32/32"},
	{key: "shoes", label: "Shoes", detail: "UK · EU · US", noun: "pairs of shoes", nounOne: "pair of shoes", category: "Shoes", system: SizeUK, fallback: "9"},
	{key: "jackets", label: "Jackets & suits", detail: "chest size", noun: "jackets", nounOne: "jacket", category: "Outerwear", system: SizeUKTailored, fallback: "40R"},
}

func SizeRows(owned []OwnedSize, mine []MySize) ([]SizeRow, []MySize) {
	rows := make([]SizeRow, 0, len(sizeRowDefs))
	used := make([]bool, len(mine))
	for _, def := range sizeRowDefs {
		row := SizeRow{
			Key: def.key, Label: def.label, Detail: def.detail, Noun: def.noun, NounOne: def.nounOne,
			Category: def.category, System: def.system,
		}
		for i, m := range mine {
			if m.Category != def.category || m.Size.System != def.system {
				continue
			}
			used[i] = true
			if m.Brand == "" {
				saved := m.Size
				row.Saved = &saved
				continue
			}
			row.Exceptions = append(row.Exceptions, m)
		}
		if s, ok := SuggestSize(owned, SizeRowQuery{Category: def.category, System: def.system}); ok {
			row.Suggestion = &s
		}
		rows = append(rows, row)
	}

	var other []MySize
	for i, m := range mine {
		if !used[i] {
			other = append(other, m)
		}
	}
	return rows, other
}

func SuggestSize(owned []OwnedSize, q SizeRowQuery) (SizeSuggestion, bool) {
	counts := map[string]int{}
	total := 0
	for _, o := range owned {
		if o.Category != q.Category || o.Size.System != q.System {
			continue
		}
		counts[o.Size.Value] += o.Count
		total += o.Count
	}
	if total == 0 {
		return SizeSuggestion{}, false
	}

	var best string
	for value, n := range counts {
		switch {
		case best == "", n > counts[best]:
			best = value
		case n == counts[best] && compareSizeValues(q.System, value, best) < 0:
			best = value
		}
	}
	count := counts[best]
	return SizeSuggestion{
		Size:      Size{System: q.System, Value: best},
		Count:     count,
		Total:     total,
		Confident: total >= confidentSizeMinItems && count*100 >= confidentSizeSharePct*total,
	}, true
}

func (r SizeRow) CountNoun(n int) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", r.NounOne)
	}
	return fmt.Sprintf("%d %s", n, r.Noun)
}

func (r SizeRow) Anchor() Size {
	if r.Saved != nil {
		return *r.Saved
	}
	if r.Suggestion != nil {
		return r.Suggestion.Size
	}
	for _, def := range sizeRowDefs {
		if def.category == r.Category && def.system == r.System {
			return Size{System: r.System, Value: def.fallback}
		}
	}
	return Size{System: r.System}
}

func (r SizeRow) Choices() []string {
	anchor := r.Anchor().Value
	switch r.System {
	case SizeWaistLeg:
		return nil
	case SizeUKTailored:
		anchor, _ = SplitTailored(anchor)
	}
	return choiceWindow(r.Options(), anchor)
}

func (r SizeRow) Options() []string {
	switch {
	case r.System == SizeUKTailored:
		return numberRange(34, 50, 1)
	case isTypedSystem(r.Category, r.System):
		return halfSizes(shoeRanges[r.System])
	}
	return SizeOptions(r.Category, r.System)
}

func choiceWindow(options []string, anchor string) []string {
	if len(options) <= sizeChoiceShowAllMax {
		return options
	}
	i := max(slices.Index(options, anchor), 0)
	start := min(max(i-sizeChoiceWindow/2, 0), len(options)-sizeChoiceWindow)
	return options[start : start+sizeChoiceWindow]
}

func halfSizes(r typedRange) []string {
	var out []string
	for v := r.min; v <= r.max; v += 0.5 {
		out = append(out, strconv.FormatFloat(v, 'f', -1, 64))
	}
	return out
}

type WaistLegStep struct {
	Waist int
	Leg   int
}

func StepWaistLeg(value string, step WaistLegStep) (string, bool) {
	waist, leg, ok := SplitWaistLeg(value)
	if !ok {
		return "", false
	}
	waist += step.Waist
	leg += step.Leg
	if waist < minWaist || waist > maxWaist || leg < minLeg || leg > maxLeg {
		return "", false
	}
	return fmt.Sprintf("%d%s%d", waist, waistLegSeparator, leg), true
}

func SplitWaistLeg(value string) (int, int, bool) {
	w, l, ok := strings.Cut(value, waistLegSeparator)
	if !ok {
		return 0, 0, false
	}
	waist, errW := strconv.Atoi(w)
	leg, errL := strconv.Atoi(l)
	if errW != nil || errL != nil {
		return 0, 0, false
	}
	return waist, leg, true
}

func SplitTailored(value string) (string, string) {
	for _, cut := range TailoredCuts {
		if chest, ok := strings.CutSuffix(value, cut); ok {
			return chest, cut
		}
	}
	return value, defaultTailoredCut
}
