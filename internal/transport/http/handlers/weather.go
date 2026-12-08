package handlers

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

type WeatherReporter interface {
	Today(ctx context.Context) (service.WeatherReport, error)
}

type WeatherHandler struct {
	logger  *slog.Logger
	weather WeatherReporter
}

func NewWeatherHandler(logger *slog.Logger, weather WeatherReporter) *WeatherHandler {
	return &WeatherHandler{logger: logger, weather: weather}
}

// ShowToday renders the weather badge fragment. It always responds 200 so the
// badge degrades to a notice instead of an error.
func (h *WeatherHandler) ShowToday(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's weather", slog.Any("error", err))
		report = service.WeatherReport{Location: &service.Location{}}
	}
	templ.Handler(components.WeatherBadge(report)).ServeHTTP(w, r)
}
