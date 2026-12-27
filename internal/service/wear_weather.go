package service

import (
	"context"
	"log/slog"
	"time"

	"gothreads/internal/identity"
)

const coatThermometerMinDays = 3

type WearWeather interface {
	ByDays(ctx context.Context, in WeatherDaysInput) (map[time.Time]RecordedWeather, error)
}

type WearUnits interface {
	GetSettings(ctx context.Context) (Settings, error)
}

type CoatThermometer struct {
	MinC float64
	MaxC float64
	Days int
}

func (s *WearService) WithWeather(weather WearWeather, units WearUnits) *WearService {
	s.weather, s.units = weather, units
	return s
}

func (s *WearService) addWeather(ctx context.Context, item Item, h *ItemHistory) {
	if s.weather == nil || len(h.Wears) == 0 {
		return
	}

	seen := map[string]bool{}
	var days []time.Time
	for _, w := range h.Wears {
		key := w.WornOn.Format(time.DateOnly)
		if !seen[key] {
			seen[key] = true
			days = append(days, w.WornOn)
		}
	}
	byDay, err := s.weather.ByDays(ctx, WeatherDaysInput{UserID: identity.GetFromContext(ctx).UserID, Days: days})
	if err != nil {
		slog.WarnContext(ctx, "failed to load weather for item history", slog.Any("error", err), slog.String("item_id", item.ID.String()))
		return
	}
	if len(byDay) == 0 {
		return
	}
	if s.units != nil {
		settings, err := s.units.GetSettings(ctx)
		if err != nil {
			slog.WarnContext(ctx, "failed to load units for item history", slog.Any("error", err))
		} else if settings.Units != "" {
			h.Units = settings.Units
		}
	}
	byKey := make(map[string]RecordedWeather, len(byDay))
	for day, w := range byDay {
		byKey[day.Format(time.DateOnly)] = w
	}

	for i := range h.Wears {
		if w, ok := byKey[h.Wears[i].WornOn.Format(time.DateOnly)]; ok {
			h.Wears[i].Weather = &w
		}
	}
	if item.Category == "Outerwear" {
		h.Coat = coatThermometer(byKey)
	}
}

func coatThermometer(byKey map[string]RecordedWeather) *CoatThermometer {
	if len(byKey) < coatThermometerMinDays {
		return nil
	}
	var coat *CoatThermometer
	for _, w := range byKey {
		if coat == nil {
			coat = &CoatThermometer{MinC: w.TempMinC, MaxC: w.TempMaxC}
		}
		coat.MinC = min(coat.MinC, w.TempMinC)
		coat.MaxC = max(coat.MaxC, w.TempMaxC)
		coat.Days++
	}
	return coat
}
