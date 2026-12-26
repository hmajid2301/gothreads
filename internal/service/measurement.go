package service

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

var ErrMeasurementInvalid = errors.New("measurement invalid")

type MeasurementKind string

const (
	MeasureHeight     MeasurementKind = "height"
	MeasureChest      MeasurementKind = "chest"
	MeasureWaist      MeasurementKind = "waist"
	MeasureHips       MeasurementKind = "hips"
	MeasureInsideLeg  MeasurementKind = "inside_leg"
	MeasureNeck       MeasurementKind = "neck"
	MeasureShoulder   MeasurementKind = "shoulder"
	MeasureSleeve     MeasurementKind = "sleeve"
	MeasureFootLength MeasurementKind = "foot_length"
	MeasureFootWidth  MeasurementKind = "foot_width"
	MeasureWeight     MeasurementKind = "weight"
)

var MeasurementKinds = []MeasurementKind{
	MeasureHeight, MeasureChest, MeasureWaist, MeasureHips, MeasureInsideLeg, MeasureNeck,
	MeasureShoulder, MeasureSleeve, MeasureFootLength, MeasureFootWidth, MeasureWeight,
}

const (
	mmPerInch      = 25.4
	gramsPerPound  = 453.59237
	maxLengthMM    = 3000
	maxWeightGrams = 500000
)

var measurementLabels = map[MeasurementKind]string{
	MeasureHeight:     "Height",
	MeasureChest:      "Chest",
	MeasureWaist:      "Waist",
	MeasureHips:       "Hips",
	MeasureInsideLeg:  "Inside leg",
	MeasureNeck:       "Neck",
	MeasureShoulder:   "Shoulder",
	MeasureSleeve:     "Sleeve",
	MeasureFootLength: "Foot length",
	MeasureFootWidth:  "Foot width",
	MeasureWeight:     "Weight",
}

func (k MeasurementKind) Label() string {
	if label, ok := measurementLabels[k]; ok {
		return label
	}
	return string(k)
}

type Measurement struct {
	Kind      MeasurementKind
	Value     int
	UpdatedAt time.Time
}

type MeasurementError struct {
	Kind MeasurementKind
}

func (e MeasurementError) Error() string {
	return fmt.Sprintf("%s: %s", ErrMeasurementInvalid, e.Kind)
}

func (e MeasurementError) Unwrap() error { return ErrMeasurementInvalid }

func (k MeasurementKind) isWeight() bool { return k == MeasureWeight }

func (k MeasurementKind) known() bool {
	_, ok := measurementLabels[k]
	return ok
}

func FormatMeasurement(kind MeasurementKind, value int, u Units) string {
	switch {
	case kind.isWeight() && u == UnitsImperial:
		return fmt.Sprintf("%s lb", trimTrailingZero(float64(value)/gramsPerPound))
	case kind.isWeight():
		return fmt.Sprintf("%s kg", trimTrailingZero(float64(value)/1000))
	case u == UnitsImperial:
		return fmt.Sprintf("%s in", strconv.FormatFloat(math.Round(float64(value)/mmPerInch*2)/2, 'f', -1, 64))
	default:
		return fmt.Sprintf("%s cm", trimTrailingZero(float64(value)/10))
	}
}

func MeasurementInput(kind MeasurementKind, value int, u Units) string {
	if !kind.isWeight() && u == UnitsImperial {
		return trimTrailingZero(float64(value) / mmPerInch)
	}
	number, _, _ := strings.Cut(FormatMeasurement(kind, value, u), " ")
	return number
}

func trimTrailingZero(v float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
}

func ParseMeasurement(kind MeasurementKind, input string, u Units) (int, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, nil
	}
	if !kind.known() {
		return 0, MeasurementError{Kind: kind}
	}
	v, err := strconv.ParseFloat(input, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, MeasurementError{Kind: kind}
	}

	var stored float64
	limit := maxLengthMM
	switch {
	case kind.isWeight() && u == UnitsImperial:
		stored, limit = v*gramsPerPound, maxWeightGrams
	case kind.isWeight():
		stored, limit = v*1000, maxWeightGrams
	case u == UnitsImperial:
		stored = v * mmPerInch
	default:
		stored = v * 10
	}
	n := math.Round(stored)
	if n < 1 || n > float64(limit) {
		return 0, MeasurementError{Kind: kind}
	}
	return int(n), nil
}
