package service

import (
	"context"
	"fmt"
	"log/slog"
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
	// Today returns today's forecast at the coordinates, in local time there.
	Today(ctx context.Context, lat, lon float64) (Weather, error)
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
	w, err := s.forecaster.Today(ctx, settings.Location.Latitude, settings.Location.Longitude)
	if err != nil {
		s.logger.WarnContext(ctx, "weather forecast unavailable", slog.Any("error", err))
		return report, nil
	}
	report.Weather = &w
	return report, nil
}
