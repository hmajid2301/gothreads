package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"gothreads/internal/clock"
)

type Weather struct {
	Code         int
	TempMin      float64
	TempMax      float64
	PrecipChance int
	Units        Units
}

func (u Units) Temp(celsius float64) float64 {
	if u == UnitsImperial {
		return celsius*9/5 + 32
	}
	return celsius
}

func (u Units) tempSymbol() string {
	if u == UnitsImperial {
		return "°F"
	}
	return "°C"
}

func (w Weather) Condition() (emoji, label string) {
	switch c := w.Code; {
	case c == 0:
		return "☀️", "Clear"
	case c == 1:
		return "🌤️", "Mostly clear"
	case c == 2:
		return "⛅", "Partly cloudy"
	case c == 3:
		return "☁️", "Overcast"
	case c == 45 || c == 48:
		return "🌫️", "Fog"
	case c >= 51 && c <= 57:
		return "🌦️", "Drizzle"
	case c >= 61 && c <= 67, c >= 80 && c <= 82:
		return "🌧️", "Rain"
	case c >= 71 && c <= 77, c == 85 || c == 86:
		return "❄️", "Snow"
	case c >= 95 && c <= 99:
		return "⛈️", "Thunderstorm"
	default:
		return "🌡️", "Unknown"
	}
}

func (w Weather) Phrase() string {
	var phrase string
	wet := false
	switch c := w.Code; {
	case c == 0:
		phrase = "sunny"
	case c == 1:
		phrase = "bright out"
	case c == 2:
		phrase = "a bit cloudy"
	case c == 3:
		phrase = "grey out"
	case c == 45 || c == 48:
		phrase = "foggy out"
	case c >= 51 && c <= 57:
		phrase, wet = "drizzly", true
	case c >= 61 && c <= 67, c >= 80 && c <= 82:
		phrase, wet = "wet out", true
	case c >= 71 && c <= 77, c == 85 || c == 86:
		phrase, wet = "snowy", true
	case c >= 95 && c <= 99:
		phrase, wet = "stormy", true
	}
	if wet || w.PrecipChance < rainPrecipThreshold {
		return phrase
	}
	if phrase == "" {
		return "rain likely"
	}
	return fmt.Sprintf("%s, with rain likely", phrase)
}

const ForecastDays = 16

func (w Weather) Wet() bool {
	switch c := w.Code; {
	case c >= 51 && c <= 67, c >= 71 && c <= 77, c >= 80 && c <= 86, c >= 95 && c <= 99:
		return true
	}
	return w.PrecipChance >= rainPrecipThreshold
}

const outdoorLayerMaxC = 12

func (w Weather) NeedsOutdoorLayer() bool {
	return w.Wet() || w.TempMax <= outdoorLayerMaxC
}

func (w Weather) Summary() string {
	_, label := w.Condition()
	return fmt.Sprintf("%s, %s, %d%% chance of rain", label, w.Range(), w.PrecipChance)
}

func (w Weather) Range() string {
	return fmt.Sprintf("%.0f–%.0f%s", w.Units.Temp(w.TempMin), w.Units.Temp(w.TempMax), w.Units.tempSymbol())
}

func (w Weather) Badge() string {
	emoji, _ := w.Condition()
	return fmt.Sprintf("%s %.0f°", emoji, w.Units.Temp(w.TempMax))
}

type DayWeather struct {
	Day time.Time
	Weather
	Hours []HourWeather
}

type HourWeather struct {
	Time         time.Time
	Code         int
	Temp         float64
	PrecipChance int
}

func (h HourWeather) Emoji() string {
	emoji, _ := Weather{Code: h.Code}.Condition()
	return emoji
}

type WeatherReport struct {
	Location *Location
	Weather  *Weather
	Hours    []HourWeather
	Units    Units
}

func (r WeatherReport) Unavailable() bool {
	return r.Location != nil && r.Weather == nil
}

type Forecast struct {
	Timezone string
	Days     []DayWeather
}

type Forecaster interface {
	Forecast(ctx context.Context, lat, lon float64) (Forecast, error)
}

type WeatherService struct {
	logger     *slog.Logger
	settings   SettingsStore
	forecaster Forecaster
}

func NewWeatherService(logger *slog.Logger, settings SettingsStore, forecaster Forecaster) *WeatherService {
	return &WeatherService{logger: logger, settings: settings, forecaster: forecaster}
}

func (s *WeatherService) Today(ctx context.Context) (WeatherReport, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return WeatherReport{}, fmt.Errorf("failed to get weather location: %w", err)
	}
	if settings.Location == nil {
		return WeatherReport{}, nil
	}

	report := WeatherReport{Location: settings.Location, Units: settings.Units}
	forecast, err := s.forecaster.Forecast(ctx, settings.Location.Latitude, settings.Location.Longitude)
	if err != nil || len(forecast.Days) == 0 {
		s.logger.WarnContext(ctx, "weather forecast unavailable", slog.Any("error", err))
		return report, nil
	}
	s.fillTimezone(ctx, *settings.Location, forecast.Timezone)
	today := forecast.Days[0].Weather
	today.Units = settings.Units
	report.Weather = &today
	report.Hours = forecast.Days[0].Hours
	return report, nil
}

func (s *WeatherService) Forecast(ctx context.Context) (map[string]Weather, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get weather location: %w", err)
	}
	if settings.Location == nil {
		return nil, nil
	}
	forecast, err := s.forecaster.Forecast(ctx, settings.Location.Latitude, settings.Location.Longitude)
	if err != nil {
		s.logger.WarnContext(ctx, "weather forecast unavailable", slog.Any("error", err))
		return nil, nil
	}
	s.fillTimezone(ctx, *settings.Location, forecast.Timezone)
	return byDay(forecast.Days, settings.Units), nil
}

// fillTimezone backfills the zone for locations saved before the geocoder's timezone was stored.
func (s *WeatherService) fillTimezone(ctx context.Context, loc Location, timezone string) {
	if loc.Timezone != "" || !clock.Valid(timezone) {
		return
	}
	loc.Timezone = timezone
	if err := s.settings.FillLocationTimezone(ctx, loc); err != nil {
		s.logger.WarnContext(ctx, "failed to fill location timezone", slog.Any("error", err))
	}
}

func (s *WeatherService) ForecastAt(ctx context.Context, lat, lon float64) (map[string]Weather, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get weather units: %w", err)
	}
	forecast, err := s.forecaster.Forecast(ctx, lat, lon)
	if err != nil {
		s.logger.WarnContext(ctx, "weather forecast unavailable", slog.Any("error", err))
		return nil, nil
	}
	return byDay(forecast.Days, settings.Units), nil
}

func byDay(days []DayWeather, units Units) map[string]Weather {
	out := make(map[string]Weather, len(days))
	for _, d := range days {
		w := d.Weather
		w.Units = units
		out[d.Day.Format(time.DateOnly)] = w
	}
	return out
}
