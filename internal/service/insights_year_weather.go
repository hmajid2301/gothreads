package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"gothreads/internal/identity"
)

const (
	minWeatherDays = 3
	wetDayMM       = 1.0
)

type YearWeather struct {
	Units       Units
	Logged      int
	Covered     int
	MedianHighC float64
	Coldest     RecordedWeather
	Wet         int
	Assumed     bool
}

type InsightsHistory interface {
	ByRange(ctx context.Context, in WeatherRangeInput) (map[time.Time]RecordedWeather, error)
}

type InsightsSettings interface {
	GetSettings(ctx context.Context) (Settings, error)
}

type yearWeatherInput struct {
	today   time.Time
	days    map[time.Time]bool
	weather map[time.Time]RecordedWeather
	units   Units
}

func yearWeather(in yearWeatherInput) *YearWeather {
	today := dateOnly(in.today)
	out := YearWeather{Units: cmp.Or(in.units, UnitsMetric)}
	var covered []RecordedWeather
	for day := range in.days {
		if !day.Before(today) {
			continue
		}
		out.Logged++
		if w, ok := in.weather[day]; ok {
			covered = append(covered, w)
		}
	}
	if len(covered) < minWeatherDays {
		return nil
	}

	slices.SortFunc(covered, func(a, b RecordedWeather) int { return a.Day.Compare(b.Day) })
	highs := make([]float64, len(covered))
	out.Coldest = covered[0]
	for i, w := range covered {
		highs[i] = w.TempMaxC
		if w.TempMinC <= out.Coldest.TempMinC {
			out.Coldest = w
		}
		if w.PrecipitationMM >= wetDayMM {
			out.Wet++
		}
		if w.LocationBasis == WeatherHomeAssumed {
			out.Assumed = true
		}
	}
	slices.Sort(highs)
	mid := len(highs) / 2
	out.MedianHighC = highs[mid]
	if len(highs)%2 == 0 {
		out.MedianHighC = (highs[mid-1] + highs[mid]) / 2
	}
	out.Covered = len(covered)
	return &out
}

type loadYearWeatherInput struct {
	year  int
	today time.Time
	days  map[time.Time]bool
}

func (s *InsightsService) loadYearWeather(ctx context.Context, in loadYearWeatherInput) (*YearWeather, error) {
	if s.history == nil || s.settings == nil || !enoughPastDressedDays(in.days, in.today) {
		return nil, nil
	}
	from := time.Date(in.year, time.January, 1, 0, 0, 0, 0, time.UTC)
	through := from.AddDate(1, 0, -1)
	if yesterday := dateOnly(in.today).AddDate(0, 0, -1); yesterday.Before(through) {
		through = yesterday
	}
	rows, err := s.history.ByRange(ctx, WeatherRangeInput{UserID: identity.GetFromContext(ctx).UserID, From: from, Through: through})
	if err != nil {
		return nil, fmt.Errorf("failed to list recorded weather: %w", err)
	}
	weather := yearWeather(yearWeatherInput{today: in.today, days: in.days, weather: rows})
	if weather == nil {
		return nil, nil
	}
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get weather units: %w", err)
	}
	weather.Units = cmp.Or(settings.Units, weather.Units)
	return weather, nil
}

func enoughPastDressedDays(days map[time.Time]bool, today time.Time) bool {
	today = dateOnly(today)
	past := 0
	for day := range days {
		if day.Before(today) {
			past++
			if past == minWeatherDays {
				return true
			}
		}
	}
	return false
}
