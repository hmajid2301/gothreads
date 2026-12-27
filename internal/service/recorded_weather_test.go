package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitRecordedTemperature(t *testing.T) {
	for _, tt := range []struct {
		name              string
		c                 float64
		units             Units
		compact, explicit string
	}{
		{"metric default half", 8.5, "", "9°", "9°C"},
		{"negative half", -3.5, UnitsMetric, "−4°", "−4°C"},
		{"no negative zero", -.49, UnitsMetric, "0°", "0°C"},
		{"imperial converts before rounding", 9, UnitsImperial, "48°", "48°F"},
		{"imperial negative half", -22.5, UnitsImperial, "−9°", "−9°F"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.compact, CompactRecordedTemperature(tt.c, tt.units))
			assert.Equal(t, tt.explicit, ExplicitRecordedTemperature(tt.c, tt.units))
		})
	}
}

func TestUnitRecordedWeatherHigh(t *testing.T) {
	for _, tt := range []struct {
		name                string
		code                int16
		units               Units
		visible, accessible string
	}{
		{"rain", 61, UnitsMetric, "☔ 9°", "Rain · daily high 9°C"},
		{"showers imperial", 82, UnitsImperial, "☔ 48°", "Rain · daily high 48°F"},
		{"clear", 0, UnitsMetric, "☀️ 9°", "Clear · daily high 9°C"},
		{"unknown", 4, UnitsMetric, "9°", "Condition unavailable · daily high 9°C"},
		{"unassigned within WMO band", 62, UnitsMetric, "9°", "Condition unavailable · daily high 9°C"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := (RecordedWeather{TempMinC: -10, TempMaxC: 9, WeatherCode: tt.code}).HighBadge(tt.units)
			assert.Equal(t, WeatherHighBadge{Visible: tt.visible, Accessible: tt.accessible}, got)
		})
	}
}
