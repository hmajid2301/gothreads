package service_test

import (
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitWeatherService_Today(t *testing.T) {
	t.Parallel()

	london := &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12}
	rain := service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45}

	tests := []struct {
		name            string
		settings        service.Settings
		settingsErr     error
		forecast        *service.Weather
		forecastErr     error
		want            service.WeatherReport
		wantErr         bool
		wantUnavailable bool
	}{
		{name: "no location skips forecast", want: service.WeatherReport{}},
		{
			name:     "forecast at saved location",
			settings: service.Settings{Location: london},
			forecast: &rain,
			want:     service.WeatherReport{Location: london, Weather: &rain},
		},
		{
			name:            "forecast failure is unavailable, not an error",
			settings:        service.Settings{Location: london},
			forecastErr:     assert.AnError,
			want:            service.WeatherReport{Location: london},
			wantUnavailable: true,
		},
		{name: "settings error", settingsErr: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockSettingsStore(t)
			forecaster := mocks.NewMockForecaster(t)
			store.EXPECT().GetSettings(mock.Anything).Return(tt.settings, tt.settingsErr)
			if tt.forecast != nil || tt.forecastErr != nil {
				w := service.Weather{}
				if tt.forecast != nil {
					w = *tt.forecast
				}
				forecaster.EXPECT().Today(mock.Anything, 51.5, -0.12).Return(w, tt.forecastErr)
			}

			svc := service.NewWeatherService(slog.New(slog.NewTextHandler(io.Discard, nil)), store, forecaster)
			got, err := svc.Today(t.Context())

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantUnavailable, got.Unavailable())
		})
	}
}

func TestUnitWeather_Condition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		code      int
		wantEmoji string
		wantLabel string
	}{
		{0, "☀️", "Clear"},
		{2, "⛅", "Partly cloudy"},
		{45, "🌫️", "Fog"},
		{53, "🌦️", "Drizzle"},
		{63, "🌧️", "Rain"},
		{81, "🌧️", "Rain"},
		{73, "❄️", "Snow"},
		{95, "⛈️", "Thunderstorm"},
		{42, "🌡️", "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.wantLabel, func(t *testing.T) {
			t.Parallel()

			emoji, label := service.Weather{Code: tt.code}.Condition()
			assert.Equal(t, tt.wantEmoji, emoji)
			assert.Equal(t, tt.wantLabel, label)
		})
	}
}
