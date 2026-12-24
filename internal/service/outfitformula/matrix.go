package outfitformula

import (
	"fmt"

	"gothreads/internal/service/colours"
)

type Level int

const (
	LevelGood Level = iota
	LevelOK
	LevelClash
)

func (l Level) String() string {
	switch l {
	case LevelGood:
		return "good"
	case LevelOK:
		return "ok"
	case LevelClash:
		return "clash"
	}
	return ""
}

// G good, O ok, X clash. Rows and columns follow colours.Swatches.
var rows = map[string]string{
	"Beige":      "GGGGGGGGGGGGGGGGG",
	"Black":      "GGGOGOGGOGGGGGGGG",
	"Blue":       "GGGGGOGOOGGOOOGGG",
	"Brown":      "GOGGGGOGGGGGGGGGG",
	"Burgundy":   "GGGGOGGGGXOXOXOGO",
	"Green":      "GOOGGOGOGXOOXXOGO",
	"Grey":       "GGGOGGGGGGGGGGGGG",
	"Light blue": "GGOGGOGOGOOGOOOGO",
	"Navy":       "GOOGGGGGGGGGGGGGG",
	"Orange":     "GGGGXXGOGOOXXXOGO",
	"Pattern":    "GGGGOOGOGOXOOOXGO",
	"Pink":       "GGOGXOGGGXOOOXOGX",
	"Purple":     "GGOGOXGOGXOOOXOGO",
	"Red":        "GGOGXXGOGXOXXOOGX",
	"Stripes":    "GGGGOOGOGOXOOOXGO",
	"White":      "GGGGGGGGGGGGGGGGG",
	"Yellow":     "GGGGOOGOGOOXOXOGO",
}

var (
	swatchIndex = map[string]int{}
	matrix      [][]Level
)

func init() {
	matrix = make([][]Level, len(colours.Swatches))
	for i, a := range colours.Swatches {
		swatchIndex[a] = i
		row, ok := rows[a]
		if !ok || len(row) != len(colours.Swatches) {
			panic(fmt.Sprintf("outfitformula: bad matrix row for %q", a))
		}
		matrix[i] = make([]Level, len(row))
		for j, c := range row {
			switch c {
			case 'G':
				matrix[i][j] = LevelGood
			case 'O':
				matrix[i][j] = LevelOK
			case 'X':
				matrix[i][j] = LevelClash
			default:
				panic(fmt.Sprintf("outfitformula: bad matrix cell %q", c))
			}
		}
	}
}

func Harmony(a, b string) Level {
	i, okA := swatchIndex[a]
	j, okB := swatchIndex[b]
	if !okA || !okB {
		return LevelGood
	}
	return matrix[i][j]
}

func SwatchIndex(name string) (int, bool) {
	i, ok := swatchIndex[name]
	return i, ok
}

func IsPattern(swatch string) bool {
	return swatch == "Pattern" || swatch == "Stripes"
}

type Harmonies [][]Level

func EffectiveHarmonies(overrides []Override) Harmonies {
	return applyOverrides(overrides)
}

func (h Harmonies) Level(a, b string) Level {
	i, okA := swatchIndex[a]
	j, okB := swatchIndex[b]
	if !okA || !okB {
		return LevelGood
	}
	return h[i][j]
}
