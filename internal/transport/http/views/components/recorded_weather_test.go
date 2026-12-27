package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitWeatherAttribution(t *testing.T) {
	for _, tt := range []struct {
		name        string
		variant     WeatherAttributionVariant
		explanation string
	}{
		{"history and cold detail", WeatherAttributionHistory, "Daily model estimates; temperatures rounded for display."},
		{"year", WeatherAttributionYear, "Daily model estimates; not temperatures at the time you wore something."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder

			require.NoError(t, WeatherAttribution(tt.variant).Render(t.Context(), &out))

			assert.Contains(t, out.String(), `href="https://open-meteo.com/"`)
			assert.Contains(t, out.String(), "Weather data: Open-Meteo")
			assert.Contains(t, out.String(), tt.explanation)
		})
	}
}

func TestUnitWeatherHomeAssumption(t *testing.T) {
	var out strings.Builder

	require.NoError(t, WeatherHomeAssumption().Render(t.Context(), &out))

	assert.Contains(t, out.String(), "Estimated using your saved home location")
}
