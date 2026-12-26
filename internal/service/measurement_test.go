package service_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitFormatMeasurement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		kind  service.MeasurementKind
		value int
		units service.Units
		want  string
	}{
		{"metric one decimal", service.MeasureHeight, 1778, service.UnitsMetric, "177.8 cm"},
		{"metric drops trailing zero", service.MeasureHeight, 1780, service.UnitsMetric, "178 cm"},
		{"imperial height", service.MeasureHeight, 1778, service.UnitsImperial, "70 in"},
		{"imperial waist", service.MeasureWaist, 813, service.UnitsImperial, "32 in"},
		{"metric weight", service.MeasureWeight, 72500, service.UnitsMetric, "72.5 kg"},
		{"imperial weight", service.MeasureWeight, 72500, service.UnitsImperial, "159.8 lb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.FormatMeasurement(tt.kind, tt.value, tt.units))
		})
	}
}

func TestUnitParseMeasurement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		kind    service.MeasurementKind
		input   string
		units   service.Units
		want    int
		wantErr bool
	}{
		{"imperial height", service.MeasureHeight, "70", service.UnitsImperial, 1778, false},
		{"metric height", service.MeasureHeight, "177.8", service.UnitsMetric, 1778, false},
		{"metric weight", service.MeasureWeight, "72.5", service.UnitsMetric, 72500, false},
		{"blank clears", service.MeasureHeight, "  ", service.UnitsMetric, 0, false},
		{"zero", service.MeasureHeight, "0", service.UnitsMetric, 0, true},
		{"negative", service.MeasureHeight, "-3", service.UnitsMetric, 0, true},
		{"text", service.MeasureHeight, "abc", service.UnitsMetric, 0, true},
		{"too long", service.MeasureHeight, "5000", service.UnitsMetric, 0, true},
		{"too heavy", service.MeasureWeight, "501", service.UnitsMetric, 0, true},
		{"unknown kind", service.MeasurementKind("nope"), "5", service.UnitsMetric, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := service.ParseMeasurement(tt.kind, tt.input, tt.units)
			if tt.wantErr {
				require.ErrorIs(t, err, service.ErrMeasurementInvalid)
				var me service.MeasurementError
				require.ErrorAs(t, err, &me)
				assert.Equal(t, tt.kind, me.Kind)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitMeasurementImperialRoundTrip(t *testing.T) {
	t.Parallel()

	for half := 40; half <= 180; half++ {
		want := fmt.Sprintf("%g in", float64(half)/2)
		input := fmt.Sprintf("%g", float64(half)/2)
		mm, err := service.ParseMeasurement(service.MeasureWaist, input, service.UnitsImperial)
		require.NoError(t, err, input)
		assert.Equal(t, want, service.FormatMeasurement(service.MeasureWaist, mm, service.UnitsImperial))
	}
}

func TestUnitMeasurementInputRoundTrip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		kind     service.MeasurementKind
		units    service.Units
		maxDrift int
	}{
		{kind: service.MeasureChest, units: service.UnitsMetric, maxDrift: 0},
		{kind: service.MeasureChest, units: service.UnitsImperial, maxDrift: 2},
		{kind: service.MeasureWeight, units: service.UnitsMetric, maxDrift: 50},
		{kind: service.MeasureWeight, units: service.UnitsImperial, maxDrift: 50},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s %s", tt.kind, tt.units), func(t *testing.T) {
			t.Parallel()

			for stored := 500; stored <= 2000; stored += 7 {
				once, err := service.ParseMeasurement(tt.kind, service.MeasurementInput(tt.kind, stored, tt.units), tt.units)
				require.NoError(t, err)
				twice, err := service.ParseMeasurement(tt.kind, service.MeasurementInput(tt.kind, once, tt.units), tt.units)
				require.NoError(t, err)

				assert.LessOrEqual(t, abs(once-stored), tt.maxDrift, stored)
				assert.Equal(t, once, twice, stored)
			}
		})
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
