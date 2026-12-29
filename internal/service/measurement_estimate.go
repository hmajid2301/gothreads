package service

import (
	"fmt"
	"math"
	"slices"
	"strconv"
)

type MeasurementEstimate struct {
	Kind  MeasurementKind
	Min   int
	Max   int
	Basis string
}

type inchRange struct {
	min, max float64
}

type letterBody struct {
	chest, waist, hips, neck inchRange
}

// Deliberately wide generic menswear ranges: brand charts differ by an inch or more.
var letterBodies = map[string]letterBody{
	"XXS":  {chest: inchRange{30, 32}, waist: inchRange{24, 26}, hips: inchRange{31, 33}, neck: inchRange{13, 14}},
	"XS":   {chest: inchRange{32, 35}, waist: inchRange{26, 28}, hips: inchRange{33, 36}, neck: inchRange{13.5, 14.5}},
	"S":    {chest: inchRange{35, 38}, waist: inchRange{28, 31}, hips: inchRange{36, 39}, neck: inchRange{14, 15}},
	"M":    {chest: inchRange{38, 41}, waist: inchRange{31, 34}, hips: inchRange{39, 42}, neck: inchRange{15, 16}},
	"L":    {chest: inchRange{41, 44}, waist: inchRange{34, 37}, hips: inchRange{42, 45}, neck: inchRange{16, 17}},
	"XL":   {chest: inchRange{44, 47}, waist: inchRange{37, 40}, hips: inchRange{45, 48}, neck: inchRange{17, 18}},
	"XXL":  {chest: inchRange{47, 50}, waist: inchRange{40, 43}, hips: inchRange{48, 51}, neck: inchRange{18, 19}},
	"XXXL": {chest: inchRange{50, 53}, waist: inchRange{43, 46}, hips: inchRange{51, 54}, neck: inchRange{19, 20}},
}

const (
	footLengthBaseMM   = 198.8
	footLengthPerUKMM  = 8.467
	footLengthSpreadMM = 5
	euTailoredOffset   = 10
)

type estimateSource struct {
	kind     MeasurementKind
	category string
	system   SizeSystem
	noun     string
	nounOne  string
	convert  func(value string) (inchRange, bool)
	mm       func(value string) (int, int, bool)
}

var estimateSources = []estimateSource{
	{kind: MeasureChest, category: "Tops", system: SizeLetter, noun: "tops", nounOne: "top", convert: letterPart(func(b letterBody) inchRange { return b.chest })},
	{kind: MeasureChest, category: "Tops", system: SizeChest, noun: "shirts", nounOne: "shirt", convert: chestLabel(0)},
	{kind: MeasureChest, category: "Outerwear", system: SizeUKTailored, noun: "jackets", nounOne: "jacket", convert: tailoredChest(0)},
	{kind: MeasureChest, category: "Outerwear", system: SizeEUTailored, noun: "jackets", nounOne: "jacket", convert: tailoredChest(euTailoredOffset)},
	{kind: MeasureChest, category: "Outerwear", system: SizeLetter, noun: "jackets", nounOne: "jacket", convert: letterPart(func(b letterBody) inchRange { return b.chest })},
	{kind: MeasureNeck, category: "Tops", system: SizeLetter, noun: "tops", nounOne: "top", convert: letterPart(func(b letterBody) inchRange { return b.neck })},
	{kind: MeasureWaist, category: "Bottoms", system: SizeWaistLeg, noun: "pairs of trousers", nounOne: "pair of trousers", convert: waistLegPart(func(w, _ int) inchRange { return inchRange{float64(w), float64(w + 2)} })},
	{kind: MeasureWaist, category: "Bottoms", system: SizeLetter, noun: "pairs of trousers", nounOne: "pair of trousers", convert: letterPart(func(b letterBody) inchRange { return b.waist })},
	{kind: MeasureHips, category: "Bottoms", system: SizeLetter, noun: "pairs of trousers", nounOne: "pair of trousers", convert: letterPart(func(b letterBody) inchRange { return b.hips })},
	{kind: MeasureInsideLeg, category: "Bottoms", system: SizeWaistLeg, noun: "pairs of trousers", nounOne: "pair of trousers", convert: waistLegPart(func(_, l int) inchRange { return inchRange{float64(l - 1), float64(l + 1)} })},
	{kind: MeasureFootLength, category: "Shoes", system: SizeUK, noun: "pairs of shoes", nounOne: "pair of shoes", mm: footFromUK},
	{kind: MeasureFootLength, category: "Shoes", system: SizeEU, noun: "pairs of shoes", nounOne: "pair of shoes", mm: footFromConverted(func(s ShoeSizes) string { return s.EU })},
	{kind: MeasureFootLength, category: "Shoes", system: SizeUS, noun: "pairs of shoes", nounOne: "pair of shoes", mm: footFromConverted(func(s ShoeSizes) string { return s.US })},
	{kind: MeasureFootLength, category: "Shoes", system: SizeCM, noun: "pairs of shoes", nounOne: "pair of shoes", mm: footFromCM},
}

func EstimateMeasurements(owned []OwnedSize, measured []Measurement) map[MeasurementKind]MeasurementEstimate {
	out := map[MeasurementKind]MeasurementEstimate{}
	best := map[MeasurementKind]int{}
	for _, src := range estimateSources {
		if slices.ContainsFunc(measured, func(m Measurement) bool { return m.Kind == src.kind }) {
			continue
		}
		s, ok := SuggestSize(owned, SizeRowQuery{Category: src.category, System: src.system})
		if !ok || s.Count <= best[src.kind] {
			continue
		}
		lo, hi, ok := src.rangeMM(s.Size.Value)
		if !ok {
			continue
		}
		noun := src.noun
		if s.Count == 1 {
			noun = src.nounOne
		}
		best[src.kind] = s.Count
		out[src.kind] = MeasurementEstimate{
			Kind:  src.kind,
			Min:   lo,
			Max:   hi,
			Basis: fmt.Sprintf("from %d %s in %s", s.Count, noun, s.Size.String()),
		}
	}
	return out
}

func (src estimateSource) rangeMM(value string) (int, int, bool) {
	if src.mm != nil {
		return src.mm(value)
	}
	r, ok := src.convert(value)
	if !ok {
		return 0, 0, false
	}
	return inchesToMM(r.min), inchesToMM(r.max), true
}

func (e MeasurementEstimate) Format(u Units) string {
	if u == UnitsImperial {
		lo, hi := roundedRange(float64(e.Min)/mmPerInch, float64(e.Max)/mmPerInch, 0.5)
		return fmt.Sprintf("%s–%s in", lo, hi)
	}
	lo, hi := roundedRange(float64(e.Min)/10, float64(e.Max)/10, 1)
	return fmt.Sprintf("%s–%s cm", lo, hi)
}

func roundedRange(lo, hi, step float64) (string, string) {
	rlo, rhi := math.Round(lo/step)*step, math.Round(hi/step)*step
	if rhi <= rlo {
		rhi = rlo + step
	}
	return strconv.FormatFloat(rlo, 'f', -1, 64), strconv.FormatFloat(rhi, 'f', -1, 64)
}

func inchesToMM(in float64) int {
	return int(math.Round(in * mmPerInch))
}

func letterPart(part func(letterBody) inchRange) func(string) (inchRange, bool) {
	return func(value string) (inchRange, bool) {
		b, ok := letterBodies[value]
		if !ok {
			return inchRange{}, false
		}
		return part(b), true
	}
}

func chestLabel(offset int) func(string) (inchRange, bool) {
	return func(value string) (inchRange, bool) {
		n, err := strconv.Atoi(value)
		if err != nil {
			return inchRange{}, false
		}
		chest := float64(n - offset)
		return inchRange{chest - 1, chest + 1}, true
	}
}

func tailoredChest(offset int) func(string) (inchRange, bool) {
	return func(value string) (inchRange, bool) {
		chest, _ := SplitTailored(value)
		return chestLabel(offset)(chest)
	}
}

func waistLegPart(part func(waist, leg int) inchRange) func(string) (inchRange, bool) {
	return func(value string) (inchRange, bool) {
		w, l, ok := SplitWaistLeg(value)
		if !ok {
			return inchRange{}, false
		}
		return part(w, l), true
	}
}

func footFromUK(value string) (int, int, bool) {
	uk, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, 0, false
	}
	centre := int(math.Round(footLengthBaseMM + footLengthPerUKMM*uk))
	return centre - footLengthSpreadMM, centre + footLengthSpreadMM, true
}

func footFromConverted(pick func(ShoeSizes) string) func(string) (int, int, bool) {
	return func(value string) (int, int, bool) {
		uk, ok := ukShoeFor(mensShoeSizes, value, pick)
		if !ok {
			return 0, 0, false
		}
		return footFromUK(uk)
	}
}

func ukShoeFor(sizes map[string]ShoeSizes, value string, pick func(ShoeSizes) string) (string, bool) {
	var matches []string
	for uk, s := range sizes {
		if pick(s) == value {
			matches = append(matches, uk)
		}
	}
	if len(matches) == 0 {
		return "", false
	}
	return slices.MinFunc(matches, func(a, b string) int {
		c, _ := compareNumeric(a, b)
		return c
	}), true
}

func footFromCM(value string) (int, int, bool) {
	cm, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, 0, false
	}
	centre := int(math.Round(cm * 10))
	return centre - footLengthSpreadMM, centre + footLengthSpreadMM, true
}
