package service_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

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
	hours := []service.HourWeather{{Time: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC), Code: 3, Temp: 7}}

	tests := []struct {
		name            string
		settings        service.Settings
		settingsErr     error
		forecast        *service.Weather
		hours           []service.HourWeather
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
			hours:    hours,
			want:     service.WeatherReport{Location: london, Weather: &rain, Hours: hours},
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
				forecaster.EXPECT().Forecast(mock.Anything, 51.5, -0.12).
					Return([]service.DayWeather{{Day: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Weather: w, Hours: tt.hours}}, tt.forecastErr)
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

func TestUnitWeatherService_Forecast(t *testing.T) {
	t.Parallel()

	london := &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12}
	rain := service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45}
	sun := service.Weather{Code: 0, TempMin: 3, TempMax: 12}
	days := []service.DayWeather{
		{Day: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Weather: rain},
		{Day: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), Weather: sun},
	}

	tests := []struct {
		name         string
		settings     service.Settings
		settingsErr  error
		callForecast bool
		forecastErr  error
		want         map[string]service.Weather
		wantErr      bool
	}{
		{name: "no location skips forecast"},
		{
			name:         "keyed by local date",
			settings:     service.Settings{Location: london},
			callForecast: true,
			want:         map[string]service.Weather{"2026-12-09": rain, "2026-12-10": sun},
		},
		{name: "forecast failure is empty, not an error", settings: service.Settings{Location: london}, callForecast: true, forecastErr: assert.AnError},
		{name: "settings error", settingsErr: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockSettingsStore(t)
			forecaster := mocks.NewMockForecaster(t)
			store.EXPECT().GetSettings(mock.Anything).Return(tt.settings, tt.settingsErr)
			if tt.callForecast {
				forecaster.EXPECT().Forecast(mock.Anything, 51.5, -0.12).Return(days, tt.forecastErr)
			}

			svc := service.NewWeatherService(slog.New(slog.NewTextHandler(io.Discard, nil)), store, forecaster)
			got, err := svc.Forecast(t.Context())

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitWeather_Badge(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		weather service.Weather
		want    string
	}{
		{name: "rounds max temperature", weather: service.Weather{Code: 61, TempMax: 9.6}, want: "🌧️ 10°"},
		{name: "below zero", weather: service.Weather{Code: 73, TempMax: -2.2}, want: "❄️ -2°"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.weather.Badge())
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

func TestUnitWeatherService_ForecastAt(t *testing.T) {
	t.Parallel()

	sun := service.Weather{Code: 0, TempMin: 14, TempMax: 20}
	days := []service.DayWeather{{Day: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), Weather: sun}}

	tests := []struct {
		name        string
		forecastErr error
		want        map[string]service.Weather
	}{
		{name: "uses the given coordinates", want: map[string]service.Weather{"2026-12-18": sun}},
		{name: "forecast failure is empty, not an error", forecastErr: assert.AnError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			forecaster := mocks.NewMockForecaster(t)
			forecaster.EXPECT().Forecast(mock.Anything, 38.72, -9.14).Return(days, tt.forecastErr)

			svc := service.NewWeatherService(slog.New(slog.NewTextHandler(io.Discard, nil)), mocks.NewMockSettingsStore(t), forecaster)
			got, err := svc.ForecastAt(t.Context(), 38.72, -9.14)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
