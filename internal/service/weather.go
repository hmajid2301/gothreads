package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

type Weather struct {
	Code         int
	TempMin      float64
	TempMax      float64
	PrecipChance int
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

func (w Weather) Summary() string {
	_, label := w.Condition()
	return fmt.Sprintf("%s, %.0f–%.0f°C, %d%% chance of rain", label, w.TempMin, w.TempMax, w.PrecipChance)
}

func (w Weather) Badge() string {
	emoji, _ := w.Condition()
	return fmt.Sprintf("%s %.0f°", emoji, w.TempMax)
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
}

func (r WeatherReport) Unavailable() bool {
	return r.Location != nil && r.Weather == nil
}

type Forecaster interface {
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
	report.Hours = days[0].Hours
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
	return s.ForecastAt(ctx, settings.Location.Latitude, settings.Location.Longitude)
}

func (s *WeatherService) ForecastAt(ctx context.Context, lat, lon float64) (map[string]Weather, error) {
	days, err := s.forecaster.Forecast(ctx, lat, lon)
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
