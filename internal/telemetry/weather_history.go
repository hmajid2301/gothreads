package telemetry

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"gothreads/internal/service"
)

type WeatherHistoryMetrics struct {
	events metric.Int64Counter
}

func NewWeatherHistoryMetrics(provider metric.MeterProvider) (*WeatherHistoryMetrics, error) {
	events, err := provider.Meter(meterName).Int64Counter("gothreads.weather_history.events",
		metric.WithDescription("Weather history collection counts by event and source"), metric.WithUnit("{event}"))
	if err != nil {
		return nil, fmt.Errorf("failed to create weather history counter: %w", err)
	}
	return &WeatherHistoryMetrics{events: events}, nil
}

func (m *WeatherHistoryMetrics) RecordWeatherHistory(ctx context.Context, event service.WeatherHistoryEvent) {
	m.events.Add(ctx, int64(event.Count), metric.WithAttributes(attribute.String("event", event.Name), attribute.String("source", event.Source)))
}
