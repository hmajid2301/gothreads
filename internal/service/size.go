package service

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	MaxExtraSizes     = 3
	MaxOtherSizeLen   = 20
	MaxFitNoteLength  = 100
	sizeKeySeparator  = ":"
	waistLegSeparator = "/"
)

var (
	ErrSizeSystemNotAllowed = errors.New("size system not allowed for category")
	ErrSizeValueInvalid     = errors.New("size value invalid")
	ErrOtherSizeTooLong     = errors.New("other size too long")
	ErrTooManyExtraSizes    = errors.New("too many extra sizes")
	ErrExtraSizeWithoutMain = errors.New("extra size without main size")
	ErrFitInvalid           = errors.New("fit invalid")
	ErrFitNoteTooLong       = errors.New("fit note too long")
)

type SizeSystemError struct {
	System   SizeSystem
	Category string
}

func (e SizeSystemError) Error() string {
	return fmt.Sprintf("%s: %s for %q", ErrSizeSystemNotAllowed, e.System, e.Category)
}

func (e SizeSystemError) Unwrap() error { return ErrSizeSystemNotAllowed }

type SizeSystem string

const (
	SizeUK         SizeSystem = "uk"
	SizeEU         SizeSystem = "eu"
	SizeUS         SizeSystem = "us"
	SizeCM         SizeSystem = "cm"
	SizeLetter     SizeSystem = "letter"
	SizeChest      SizeSystem = "chest"
	SizeUKDress    SizeSystem = "uk_dress"
	SizeUKTailored SizeSystem = "uk_tailored"
	SizeEUTailored SizeSystem = "eu_tailored"
	SizeWaistLeg   SizeSystem = "waist_leg"
	SizeOneSize    SizeSystem = "one_size"
	SizeOther      SizeSystem = "other"
)

var sizeSystemLabels = map[SizeSystem]string{
	SizeUK:         "UK",
	SizeEU:         "EU",
	SizeUS:         "US",
	SizeCM:         "cm",
	SizeLetter:     "Letter",
	SizeChest:      "Chest",
	SizeUKDress:    "UK dress",
	SizeUKTailored: "UK tailored",
	SizeEUTailored: "EU tailored",
	SizeWaistLeg:   "Waist/leg",
	SizeOneSize:    "One size",
	SizeOther:      "Other",
}

var CategorySizeSystems = map[string][]SizeSystem{
	"Shoes":       {SizeUK, SizeEU, SizeUS, SizeCM, SizeOther},
	"Tops":        {SizeLetter, SizeChest, SizeUKDress, SizeEU, SizeOther},
	"Outerwear":   {SizeLetter, SizeUKTailored, SizeEUTailored, SizeOther},
	"Bottoms":     {SizeWaistLeg, SizeLetter, SizeUKDress, SizeOther},
	"Dresses":     {SizeLetter, SizeUKDress, SizeEU, SizeUS, SizeOther},
	"Accessories": {SizeOneSize, SizeOther},
}

var sizeSystemOrder = []SizeSystem{
	SizeUK, SizeEU, SizeUS, SizeCM, SizeLetter, SizeChest, SizeUKDress,
	SizeUKTailored, SizeEUTailored, SizeWaistLeg, SizeOneSize, SizeOther,
}

func SortSizes(sizes []Size) {
	slices.SortStableFunc(sizes, func(a, b Size) int {
		if c := slices.Index(sizeSystemOrder, a.System) - slices.Index(sizeSystemOrder, b.System); c != 0 {
			return c
		}
		return compareSizeValues(a.System, a.Value, b.Value)
	})
}

func compareSizeValues(system SizeSystem, a, b string) int {
	switch system {
	case SizeUK, SizeEU, SizeUS, SizeCM:
		if c, ok := compareNumeric(a, b); ok {
			return c
		}
	case SizeWaistLeg:
		wa, la, okA := strings.Cut(a, waistLegSeparator)
		wb, lb, okB := strings.Cut(b, waistLegSeparator)
		if okA && okB {
			cw, okW := compareNumeric(wa, wb)
			cl, okL := compareNumeric(la, lb)
			if okW && okL {
				return cmp.Or(cw, cl)
			}
		}
	case SizeOther:
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	default:
		ra, rb := sizeRank(system, a), sizeRank(system, b)
		if ra >= 0 && rb >= 0 && ra != rb {
			return ra - rb
		}
	}
	return strings.Compare(a, b)
}

func compareNumeric(a, b string) (int, bool) {
	fa, errA := strconv.ParseFloat(a, 64)
	fb, errB := strconv.ParseFloat(b, 64)
	if errA != nil || errB != nil {
		return 0, false
	}
	return cmp.Compare(fa, fb), true
}

func sizeRank(system SizeSystem, value string) int {
	for _, category := range slices.Sorted(maps.Keys(CategorySizeSystems)) {
		if i := slices.Index(SizeOptions(category, system), value); i >= 0 {
			return i
		}
	}
	return -1
}

func SystemLabel(system SizeSystem) string {
	if label, ok := sizeSystemLabels[system]; ok {
		return label
	}
	return string(system)
}

type Size struct {
	System SizeSystem `json:"system"`
	Value  string     `json:"value"`
}

func (s Size) String() string {
	switch s.System {
	case SizeUK, SizeEU, SizeUS, SizeUKDress, SizeUKTailored, SizeEUTailored:
		return fmt.Sprintf("%s %s", sizeSystemLabels[s.System][:2], s.Value)
	case SizeCM:
		return fmt.Sprintf("%s cm", s.Value)
	case SizeChest:
		return fmt.Sprintf("Chest %s", s.Value)
	default:
		return s.Value
	}
}

func (s Size) Key() string {
	return fmt.Sprintf("%s%s%s", s.System, sizeKeySeparator, s.Value)
}

func ParseSizeKey(key string) (Size, bool) {
	system, value, ok := strings.Cut(key, sizeKeySeparator)
	if !ok || value == "" {
		return Size{}, false
	}
	if _, known := sizeSystemLabels[SizeSystem(system)]; !known {
		return Size{}, false
	}
	return Size{System: SizeSystem(system), Value: value}, true
}

type Fit string

const (
	FitSmall Fit = "small"
	FitTrue  Fit = "true"
	FitLarge Fit = "large"
)

func (f Fit) Label() string {
	switch f {
	case FitSmall:
		return "Runs small"
	case FitTrue:
		return "True to size"
	case FitLarge:
		return "Runs large"
	}
	return ""
}

type ItemSize struct {
	Main    *Size
	Extra   []Size
	Fit     Fit
	FitNote string
}

func (s ItemSize) Label() string {
	if s.Main == nil {
		return ""
	}
	parts := []string{s.Main.String()}
	for _, e := range s.Extra {
		parts = append(parts, e.String())
	}
	return strings.Join(parts, " / ")
}

type typedRange struct {
	min, max float64
}

var shoeRanges = map[SizeSystem]typedRange{
	SizeUK: {1, 16},
	SizeEU: {33, 50},
	SizeUS: {1, 17},
	SizeCM: {20, 33},
}

var letterSizes = []string{"XXS", "XS", "S", "M", "L", "XL", "XXL", "XXXL"}

var waistLegPattern = regexp.MustCompile(`(?i)^w?\s*(\d+)\s*(?:[/x]|\s|l)\s*l?\s*(\d+)$`)

func isTypedSystem(category string, system SizeSystem) bool {
	_, ok := shoeRanges[system]
	return ok && category == "Shoes"
}

func SizeOptions(category string, system SizeSystem) []string {
	if isTypedSystem(category, system) {
		return nil
	}
	switch system {
	case SizeLetter:
		return slices.Clone(letterSizes)
	case SizeUKDress:
		return numberRange(4, 24, 2)
	case SizeEU:
		return numberRange(30, 52, 2)
	case SizeUS:
		if category == "Dresses" {
			return numberRange(0, 20, 2)
		}
	case SizeChest:
		return numberRange(32, 50, 1)
	case SizeUKTailored:
		return withCuts(numberRange(34, 50, 1))
	case SizeEUTailored:
		return withCuts(numberRange(44, 60, 2))
	case SizeOneSize:
		return []string{"One size"}
	}
	return nil
}

func numberRange(from, to, step int) []string {
	var out []string
	for n := from; n <= to; n += step {
		out = append(out, strconv.Itoa(n))
	}
	return out
}

func withCuts(numbers []string) []string {
	out := make([]string, 0, len(numbers)*3)
	for _, n := range numbers {
		for _, cut := range []string{"S", "R", "L"} {
			out = append(out, fmt.Sprintf("%s%s", n, cut))
		}
	}
	return out
}

func NormalizeSize(category string, in Size) (Size, error) {
	if in.System != SizeOther && !slices.Contains(CategorySizeSystems[category], in.System) {
		return Size{}, SizeSystemError{System: in.System, Category: category}
	}
	value := strings.TrimSpace(in.Value)

	switch {
	case in.System == SizeOther:
		if len([]rune(value)) > MaxOtherSizeLen {
			return Size{}, fmt.Errorf("%w: %w", ErrSizeValueInvalid, ErrOtherSizeTooLong)
		}
		if value == "" {
			return Size{}, fmt.Errorf("%w: other size must be 1-%d characters", ErrSizeValueInvalid, MaxOtherSizeLen)
		}
	case in.System == SizeWaistLeg:
		v, ok := normalizeWaistLeg(value)
		if !ok {
			return Size{}, fmt.Errorf("%w: %q is not a waist/leg size", ErrSizeValueInvalid, value)
		}
		value = v
	case isTypedSystem(category, in.System):
		v, ok := normalizeTypedNumber(value, shoeRanges[in.System])
		if !ok {
			return Size{}, fmt.Errorf("%w: %q is not a valid %s size", ErrSizeValueInvalid, value, SystemLabel(in.System))
		}
		value = v
	default:
		compact := strings.ToUpper(strings.Join(strings.Fields(value), ""))
		match := ""
		for _, option := range SizeOptions(category, in.System) {
			if strings.ToUpper(strings.ReplaceAll(option, " ", "")) == compact {
				match = option
				break
			}
		}
		if match == "" {
			return Size{}, fmt.Errorf("%w: %q is not a valid %s size", ErrSizeValueInvalid, value, SystemLabel(in.System))
		}
		value = match
	}
	return Size{System: in.System, Value: value}, nil
}

func normalizeTypedNumber(value string, r typedRange) (string, bool) {
	v, err := strconv.ParseFloat(value, 64)
	if err != nil || !(v >= r.min && v <= r.max) || math.Mod(v*2, 1) != 0 {
		return "", false
	}
	return strconv.FormatFloat(v, 'f', -1, 64), true
}

func normalizeWaistLeg(value string) (string, bool) {
	m := waistLegPattern.FindStringSubmatch(value)
	if m == nil {
		return "", false
	}
	waist, errW := strconv.Atoi(m[1])
	leg, errL := strconv.Atoi(m[2])
	if errW != nil || errL != nil || waist < 24 || waist > 48 || leg < 26 || leg > 38 {
		return "", false
	}
	return fmt.Sprintf("%d%s%d", waist, waistLegSeparator, leg), true
}

func NormalizeItemSize(category string, in ItemSize) (ItemSize, error) {
	out := ItemSize{Fit: in.Fit, FitNote: strings.TrimSpace(in.FitNote)}

	switch out.Fit {
	case "", FitSmall, FitTrue, FitLarge:
	default:
		return ItemSize{}, fmt.Errorf("%w: %q", ErrFitInvalid, out.Fit)
	}
	if len([]rune(out.FitNote)) > MaxFitNoteLength {
		return ItemSize{}, ErrFitNoteTooLong
	}

	if in.Main == nil {
		if len(in.Extra) > 0 {
			return ItemSize{}, ErrExtraSizeWithoutMain
		}
		out.Fit, out.FitNote = "", ""
		return out, nil
	}
	if len(in.Extra) > MaxExtraSizes {
		return ItemSize{}, ErrTooManyExtraSizes
	}

	main, err := NormalizeSize(category, *in.Main)
	if err != nil {
		return ItemSize{}, err
	}
	out.Main = &main

	seen := map[string]bool{main.Key(): true}
	for _, extra := range in.Extra {
		n, err := NormalizeSize(category, extra)
		if err != nil {
			return ItemSize{}, err
		}
		if seen[n.Key()] {
			continue
		}
		seen[n.Key()] = true
		out.Extra = append(out.Extra, n)
	}
	return out, nil
}
