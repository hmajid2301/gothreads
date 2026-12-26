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
	londonTZ := &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London"}
	rain := service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45}
	rainImperial := service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45, Units: service.UnitsImperial}
	hours := []service.HourWeather{{Time: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC), Code: 3, Temp: 7}}

	tests := []struct {
		name            string
		settings        service.Settings
		settingsErr     error
		forecast        *service.Weather
		hours           []service.HourWeather
		forecastErr     error
		forecastTZ      string
		want            service.WeatherReport
		wantFill        *service.Location
		wantErr         bool
		wantUnavailable bool
	}{
		{name: "no location skips forecast", want: service.WeatherReport{}},
		{
			name:       "fills a missing location timezone from the forecast",
			settings:   service.Settings{Location: london},
			forecast:   &rain,
			forecastTZ: "Europe/London",
			want:       service.WeatherReport{Location: london, Weather: &rain},
			wantFill:   &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London"},
		},
		{
			name:       "keeps a stored location timezone",
			settings:   service.Settings{Location: londonTZ},
			forecast:   &rain,
			forecastTZ: "Europe/Paris",
			want:       service.WeatherReport{Location: londonTZ, Weather: &rain},
		},
		{
			name:       "ignores an unknown forecast timezone",
			settings:   service.Settings{Location: london},
			forecast:   &rain,
			forecastTZ: "GMT+99",
			want:       service.WeatherReport{Location: london, Weather: &rain},
		},
		{
			name:     "forecast at saved location",
			settings: service.Settings{Location: london},
			forecast: &rain,
			hours:    hours,
			want:     service.WeatherReport{Location: london, Weather: &rain, Hours: hours},
		},
		{
			name:     "carries imperial units",
			settings: service.Settings{Location: london, Units: service.UnitsImperial},
			forecast: &rain,
			hours:    hours,
			want:     service.WeatherReport{Location: london, Weather: &rainImperial, Hours: hours, Units: service.UnitsImperial},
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
				forecaster.EXPECT().Forecast(mock.Anything, 51.5, -0.12).Return(service.Forecast{
					Timezone: tt.forecastTZ,
					Days:     []service.DayWeather{{Day: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Weather: w, Hours: tt.hours}},
				}, tt.forecastErr)
			}
			if tt.wantFill != nil {
				store.EXPECT().FillLocationTimezone(mock.Anything, *tt.wantFill).Return(nil)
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
		{
			name:         "carries imperial units",
			settings:     service.Settings{Location: london, Units: service.UnitsImperial},
			callForecast: true,
			want:         map[string]service.Weather{"2026-12-09": imperial(rain), "2026-12-10": imperial(sun)},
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
				forecaster.EXPECT().Forecast(mock.Anything, 51.5, -0.12).Return(service.Forecast{Days: days}, tt.forecastErr)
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
		{name: "explicit metric", weather: service.Weather{Code: 61, TempMax: 9.6, Units: service.UnitsMetric}, want: "🌧️ 10°"},
		{name: "imperial converts to fahrenheit", weather: service.Weather{Code: 61, TempMax: 10, Units: service.UnitsImperial}, want: "🌧️ 50°"},
		{name: "imperial below freezing", weather: service.Weather{Code: 73, TempMax: -2.2, Units: service.UnitsImperial}, want: "❄️ 28°"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.weather.Badge())
		})
	}
}

func TestUnitWeather_Summary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		weather   service.Weather
		wantRange string
		want      string
	}{
		{
			name:      "default is metric",
			weather:   service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45},
			wantRange: "7–10°C",
			want:      "Rain, 7–10°C, 45% chance of rain",
		},
		{
			name:      "metric rounds",
			weather:   service.Weather{Code: 0, TempMin: 11.6, TempMax: 20.4, Units: service.UnitsMetric},
			wantRange: "12–20°C",
			want:      "Clear, 12–20°C, 0% chance of rain",
		},
		{
			name:      "imperial",
			weather:   service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45, Units: service.UnitsImperial},
			wantRange: "45–50°F",
			want:      "Rain, 45–50°F, 45% chance of rain",
		},
		{
			name:      "imperial below freezing",
			weather:   service.Weather{Code: 73, TempMin: -20, TempMax: -2.2, Units: service.UnitsImperial},
			wantRange: "-4–28°F",
			want:      "Snow, -4–28°F, 0% chance of rain",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantRange, tt.weather.Range())
			assert.Equal(t, tt.want, tt.weather.Summary())
		})
	}
}

func TestUnitUnits_Temp(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		units   service.Units
		celsius float64
		want    float64
	}{
		{name: "unset is celsius", units: "", celsius: 10, want: 10},
		{name: "metric is celsius", units: service.UnitsMetric, celsius: -3.5, want: -3.5},
		{name: "imperial freezing", units: service.UnitsImperial, celsius: 0, want: 32},
		{name: "imperial warm", units: service.UnitsImperial, celsius: 25, want: 77},
		{name: "imperial crossover", units: service.UnitsImperial, celsius: -40, want: -40},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.InDelta(t, tt.want, tt.units.Temp(tt.celsius), 0.001)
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

func TestUnitWeather_Phrase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		weather service.Weather
		want    string
	}{
		{name: "clear", weather: service.Weather{Code: 0}, want: "sunny"},
		{name: "mostly clear", weather: service.Weather{Code: 1}, want: "bright out"},
		{name: "partly cloudy", weather: service.Weather{Code: 2}, want: "a bit cloudy"},
		{name: "overcast", weather: service.Weather{Code: 3}, want: "grey out"},
		{name: "fog", weather: service.Weather{Code: 48}, want: "foggy out"},
		{name: "drizzle", weather: service.Weather{Code: 53}, want: "drizzly"},
		{name: "rain", weather: service.Weather{Code: 63}, want: "wet out"},
		{name: "showers", weather: service.Weather{Code: 81}, want: "wet out"},
		{name: "snow", weather: service.Weather{Code: 73}, want: "snowy"},
		{name: "thunderstorm", weather: service.Weather{Code: 95}, want: "stormy"},
		{name: "grey with rain likely", weather: service.Weather{Code: 3, PrecipChance: 40}, want: "grey out, with rain likely"},
		{name: "rain chance below the threshold", weather: service.Weather{Code: 2, PrecipChance: 39}, want: "a bit cloudy"},
		{name: "rainy code does not repeat the rain", weather: service.Weather{Code: 63, PrecipChance: 90}, want: "wet out"},
		{name: "unknown code", weather: service.Weather{Code: 42}, want: ""},
		{name: "unknown code with rain likely", weather: service.Weather{Code: 42, PrecipChance: 60}, want: "rain likely"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.weather.Phrase())
		})
	}
}

func TestUnitWeather_Wet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		weather service.Weather
		want    bool
	}{
		{name: "clear and dry", weather: service.Weather{Code: 0}},
		{name: "fog stays dry", weather: service.Weather{Code: 45, PrecipChance: 20}},
		{name: "drizzle", weather: service.Weather{Code: 53}, want: true},
		{name: "rain", weather: service.Weather{Code: 63}, want: true},
		{name: "showers", weather: service.Weather{Code: 81}, want: true},
		{name: "snow", weather: service.Weather{Code: 73}, want: true},
		{name: "thunderstorm", weather: service.Weather{Code: 95}, want: true},
		{name: "rain likely on a grey day", weather: service.Weather{Code: 3, PrecipChance: 40}, want: true},
		{name: "rain chance below the threshold", weather: service.Weather{Code: 3, PrecipChance: 39}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.weather.Wet())
		})
	}
}

func TestUnitWeatherService_ForecastAt(t *testing.T) {
	t.Parallel()

	sun := service.Weather{Code: 0, TempMin: 14, TempMax: 20}
	days := []service.DayWeather{{Day: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), Weather: sun}}

	tests := []struct {
		name         string
		settings     service.Settings
		settingsErr  error
		callForecast bool
		forecastErr  error
		want         map[string]service.Weather
		wantErr      bool
	}{
		{name: "uses the given coordinates", callForecast: true, want: map[string]service.Weather{"2026-12-18": sun}},
		{name: "carries imperial units", settings: service.Settings{Units: service.UnitsImperial}, callForecast: true, want: map[string]service.Weather{"2026-12-18": imperial(sun)}},
		{name: "forecast failure is empty, not an error", callForecast: true, forecastErr: assert.AnError},
		{name: "settings error", settingsErr: assert.AnError, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockSettingsStore(t)
			forecaster := mocks.NewMockForecaster(t)
			store.EXPECT().GetSettings(mock.Anything).Return(tt.settings, tt.settingsErr)
			if tt.callForecast {
				forecaster.EXPECT().Forecast(mock.Anything, 38.72, -9.14).Return(service.Forecast{Days: days}, tt.forecastErr)
			}

			svc := service.NewWeatherService(slog.New(slog.NewTextHandler(io.Discard, nil)), store, forecaster)
			got, err := svc.ForecastAt(t.Context(), 38.72, -9.14)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func imperial(w service.Weather) service.Weather {
	w.Units = service.UnitsImperial
	return w
}
