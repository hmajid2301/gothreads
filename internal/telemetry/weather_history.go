package telemetry

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"gothreads/internal/service"
)

const weatherExhaustedEvent = "exhausted_batches"

type WeatherHistoryMetrics struct {
	events    metric.Int64Counter
	exhausted metric.Int64Counter

	mu     sync.Mutex
	tick   time.Time
	oldest int64
}

func NewWeatherHistoryMetrics(provider metric.MeterProvider) (*WeatherHistoryMetrics, error) {
	meter := provider.Meter(meterName)
	m := &WeatherHistoryMetrics{}
	var err error
	m.events, err = meter.Int64Counter("gothreads.weather_history.events",
		metric.WithDescription("Weather history collection counts by event and source"), metric.WithUnit("{event}"))
	if err != nil {
		return nil, fmt.Errorf("failed to create weather history counter: %w", err)
	}
	m.exhausted, err = meter.Int64Counter("gothreads.weather_history.exhausted_batches",
		metric.WithDescription("Weather history fetches that failed on their last attempt"), metric.WithUnit("{batch}"))
	if err != nil {
		return nil, fmt.Errorf("failed to create weather history exhausted counter: %w", err)
	}
	_, err = meter.Int64ObservableGauge("gothreads.weather_history.oldest_missing_day_age",
		metric.WithDescription("Age of the oldest activity day still missing weather, across users planned at the latest sweep"),
		metric.WithUnit("d"),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if !m.tick.IsZero() {
				o.Observe(m.oldest)
			}
			return nil
		}))
	if err != nil {
		return nil, fmt.Errorf("failed to create weather history backlog gauge: %w", err)
	}
	return m, nil
}

func (m *WeatherHistoryMetrics) RecordWeatherHistory(ctx context.Context, event service.WeatherHistoryEvent) {
	if event.Name == weatherExhaustedEvent {
		m.exhausted.Add(ctx, int64(event.Count), metric.WithAttributes(attribute.String("source", event.Source)))
		return
	}
	m.events.Add(ctx, int64(event.Count), metric.WithAttributes(attribute.String("event", event.Name), attribute.String("source", event.Source)))
}

func (m *WeatherHistoryMetrics) RecordWeatherBacklog(_ context.Context, backlog service.WeatherBacklog) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case backlog.Tick.After(m.tick):
		m.tick, m.oldest = backlog.Tick, int64(backlog.OldestMissingDays)
	case backlog.Tick.Equal(m.tick):
		m.oldest = max(m.oldest, int64(backlog.OldestMissingDays))
	}
}
