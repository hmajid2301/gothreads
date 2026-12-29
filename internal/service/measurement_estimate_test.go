package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitEstimateMeasurements(t *testing.T) {
	t.Parallel()

	letter := func(v string) service.Size { return service.Size{System: service.SizeLetter, Value: v} }
	waistLeg := func(v string) service.Size { return service.Size{System: service.SizeWaistLeg, Value: v} }

	tests := []struct {
		name     string
		owned    []service.OwnedSize
		measured []service.Measurement
		want     map[service.MeasurementKind]service.MeasurementEstimate
	}{
		{
			name: "no clothes means no estimates",
			want: map[service.MeasurementKind]service.MeasurementEstimate{},
		},
		{
			name:  "letter tops give chest and neck",
			owned: []service.OwnedSize{{Category: "Tops", Size: letter("M"), Count: 4}, {Category: "Tops", Size: letter("L"), Count: 1}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureChest: {Kind: service.MeasureChest, Min: 965, Max: 1041, Basis: "from 4 tops in M"},
				service.MeasureNeck:  {Kind: service.MeasureNeck, Min: 381, Max: 406, Basis: "from 4 tops in M"},
			},
		},
		{
			name:  "waist and leg trousers give waist and inside leg",
			owned: []service.OwnedSize{{Category: "Bottoms", Brand: "Levi's", Size: waistLeg("32/32"), Count: 2}, {Category: "Bottoms", Size: waistLeg("34/30"), Count: 1}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureWaist:     {Kind: service.MeasureWaist, Min: 813, Max: 864, Basis: "from 2 pairs of trousers in 32/32"},
				service.MeasureInsideLeg: {Kind: service.MeasureInsideLeg, Min: 787, Max: 838, Basis: "from 2 pairs of trousers in 32/32"},
			},
		},
		{
			name:  "letter trousers give waist and hips",
			owned: []service.OwnedSize{{Category: "Bottoms", Size: letter("S"), Count: 1}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureWaist: {Kind: service.MeasureWaist, Min: 711, Max: 787, Basis: "from 1 pair of trousers in S"},
				service.MeasureHips:  {Kind: service.MeasureHips, Min: 914, Max: 991, Basis: "from 1 pair of trousers in S"},
			},
		},
		{
			name:  "UK shoes give foot length",
			owned: []service.OwnedSize{{Category: "Shoes", Size: service.Size{System: service.SizeUK, Value: "9"}, Count: 3}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureFootLength: {Kind: service.MeasureFootLength, Min: 270, Max: 280, Basis: "from 3 pairs of shoes in UK 9"},
			},
		},
		{
			name:  "EU shoes convert through UK",
			owned: []service.OwnedSize{{Category: "Shoes", Size: service.Size{System: service.SizeEU, Value: "43"}, Count: 1}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureFootLength: {Kind: service.MeasureFootLength, Min: 270, Max: 280, Basis: "from 1 pair of shoes in EU 43"},
			},
		},
		{
			name:  "shoe sizes in cm are the foot length",
			owned: []service.OwnedSize{{Category: "Shoes", Size: service.Size{System: service.SizeCM, Value: "27.5"}, Count: 1}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureFootLength: {Kind: service.MeasureFootLength, Min: 270, Max: 280, Basis: "from 1 pair of shoes in 27.5 cm"},
			},
		},
		{
			name: "the source with the most items wins",
			owned: []service.OwnedSize{
				{Category: "Tops", Size: letter("M"), Count: 1},
				{Category: "Outerwear", Size: service.Size{System: service.SizeUKTailored, Value: "42R"}, Count: 2},
			},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureChest: {Kind: service.MeasureChest, Min: 1041, Max: 1092, Basis: "from 2 jackets in UK 42R"},
				service.MeasureNeck:  {Kind: service.MeasureNeck, Min: 381, Max: 406, Basis: "from 1 top in M"},
			},
		},
		{
			name:  "chest-size shirts and EU tailoring",
			owned: []service.OwnedSize{{Category: "Tops", Size: service.Size{System: service.SizeChest, Value: "40"}, Count: 2}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureChest: {Kind: service.MeasureChest, Min: 991, Max: 1041, Basis: "from 2 shirts in Chest 40"},
			},
		},
		{
			name:  "EU tailored jackets subtract ten",
			owned: []service.OwnedSize{{Category: "Outerwear", Size: service.Size{System: service.SizeEUTailored, Value: "50L"}, Count: 1}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureChest: {Kind: service.MeasureChest, Min: 991, Max: 1041, Basis: "from 1 jacket in EU 50L"},
			},
		},
		{
			name:     "measured kinds are not estimated",
			owned:    []service.OwnedSize{{Category: "Tops", Size: letter("M"), Count: 2}},
			measured: []service.Measurement{{Kind: service.MeasureChest, Value: 1000}},
			want: map[service.MeasurementKind]service.MeasurementEstimate{
				service.MeasureNeck: {Kind: service.MeasureNeck, Min: 381, Max: 406, Basis: "from 2 tops in M"},
			},
		},
		{
			name: "sizes with no generic mapping are ignored",
			owned: []service.OwnedSize{
				{Category: "Tops", Size: service.Size{System: service.SizeOther, Value: "Slim 2"}, Count: 5},
				{Category: "Accessories", Size: service.Size{System: service.SizeOneSize, Value: "One size"}, Count: 3},
				{Category: "Dresses", Size: letter("M"), Count: 2},
			},
			want: map[service.MeasurementKind]service.MeasurementEstimate{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.EstimateMeasurements(tt.owned, tt.measured)

			assert.Equal(t, tt.want, got)
			for kind := range got {
				assert.NotContains(t, []service.MeasurementKind{service.MeasureHeight, service.MeasureWeight}, kind)
			}
		})
	}
}

func TestUnitMeasurementEstimate_Format(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		kind  service.MeasurementKind
		min   int
		max   int
		units service.Units
		want  string
	}{
		{name: "metric whole centimetres", kind: service.MeasureChest, min: 965, max: 1041, units: service.UnitsMetric, want: "97–104 cm"},
		{name: "imperial half inches", kind: service.MeasureNeck, min: 381, max: 406, units: service.UnitsImperial, want: "15–16 in"},
		{name: "imperial keeps the half", kind: service.MeasureFootLength, min: 270, max: 280, units: service.UnitsImperial, want: "10.5–11 in"},
		{name: "rounding never collapses the range", kind: service.MeasureNeck, min: 381, max: 383, units: service.UnitsMetric, want: "38–39 cm"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.MeasurementEstimate{Kind: tt.kind, Min: tt.min, Max: tt.max}.Format(tt.units)

			assert.Equal(t, tt.want, got)
		})
	}
}
