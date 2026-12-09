package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// Weather is one day's forecast at the user's location.
type Weather struct {
	// Code is the WMO weather interpretation code.
	Code         int
	TempMin      float64
	TempMax      float64
	PrecipChance int
}

// Condition returns an emoji and a short label for the weather code.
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

// Summary is a one-line description used in AI prompts.
func (w Weather) Summary() string {
	_, label := w.Condition()
	return fmt.Sprintf("%s, %.0f–%.0f°C, %d%% chance of rain", label, w.TempMin, w.TempMax, w.PrecipChance)
}

// Badge is the short form shown on a calendar day, e.g. "🌧️ 10°".
func (w Weather) Badge() string {
	emoji, _ := w.Condition()
	return fmt.Sprintf("%s %.0f°", emoji, w.TempMax)
}

// DayWeather is the forecast for one local date at the forecast location.
type DayWeather struct {
	Day time.Time
	Weather
}

// WeatherReport is today's weather for the user. Location is nil when none is
// saved; Weather is nil when there is no location or the forecast failed.
type WeatherReport struct {
	Location *Location
	Weather  *Weather
}

// Unavailable reports whether a location is saved but the forecast failed.
func (r WeatherReport) Unavailable() bool {
	return r.Location != nil && r.Weather == nil
}

type Forecaster interface {
	// Forecast returns the daily forecast at the coordinates, starting today
	// in local time there.
	Forecast(ctx context.Context, lat, lon float64) ([]DayWeather, error)
}

type WeatherService struct {
	logger     *slog.Logger
	settings   SettingsStore
	forecaster Forecaster
}

func NewWeatherService(logger *slog.Logger, settings SettingsStore, forecaster Forecaster) *WeatherService {
	return &WeatherService{logger: logger, settings: settings, forecaster: forecaster}
}

// Today returns the weather at the user's saved location. A forecast failure
// is logged and reported as Unavailable rather than returned as an error.
func (s *WeatherService) Today(ctx context.Context) (WeatherReport, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return WeatherReport{}, fmt.Errorf("failed to get weather location: %w", err)
	}
	if settings.Location == nil {
		return WeatherReport{}, nil
	}

	report := WeatherReport{Location: settings.Location}
	days, err := s.forecaster.Forecast(ctx, settings.Location.Latitude, settings.Location.Longitude)
	if err != nil || len(days) == 0 {
		s.logger.WarnContext(ctx, "weather forecast unavailable", slog.Any("error", err))
		return report, nil
	}
	report.Weather = &days[0].Weather
	return report, nil
}

// Forecast returns the coming week's weather at the user's saved location,
// keyed by local date (time.DateOnly). It is empty when no location is saved
// or the forecast fails (logged), so callers can simply leave badges out.
func (s *WeatherService) Forecast(ctx context.Context) (map[string]Weather, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get weather location: %w", err)
	}
	if settings.Location == nil {
		return nil, nil
	}

	days, err := s.forecaster.Forecast(ctx, settings.Location.Latitude, settings.Location.Longitude)
	if err != nil {
		s.logger.WarnContext(ctx, "weather forecast unavailable", slog.Any("error", err))
		return nil, nil
	}
	byDay := make(map[string]Weather, len(days))
	for _, d := range days {
		byDay[d.Day.Format(time.DateOnly)] = d.Weather
	}
	return byDay, nil
}
