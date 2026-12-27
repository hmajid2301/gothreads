package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type QueueBacklog struct {
	Queue         string
	State         string
	Jobs          int64
	OldestSeconds float64
}

type BacklogReader interface {
	Backlog(ctx context.Context) ([]QueueBacklog, error)
}

func RegisterRiverBacklog(provider metric.MeterProvider, reader BacklogReader, logger *slog.Logger) error {
	meter := provider.Meter(meterName)
	jobs, err := meter.Int64ObservableGauge("gothreads.river.backlog",
		metric.WithDescription("River jobs waiting or in progress, by queue and state"), metric.WithUnit("{job}"))
	if err != nil {
		return fmt.Errorf("failed to create river backlog gauge: %w", err)
	}
	oldest, err := meter.Float64ObservableGauge("gothreads.river.oldest_job_age",
		metric.WithDescription("Age of the oldest job since it was scheduled, by queue and state"), metric.WithUnit("s"))
	if err != nil {
		return fmt.Errorf("failed to create river job age gauge: %w", err)
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		backlog, err := reader.Backlog(ctx)
		if err != nil {
			logger.WarnContext(ctx, "failed to read river backlog for metrics", slog.Any("error", err))
			return nil
		}
		for _, b := range backlog {
			attrs := metric.WithAttributes(attribute.String("queue", b.Queue), attribute.String("state", b.State))
			o.ObserveInt64(jobs, b.Jobs, attrs)
			o.ObserveFloat64(oldest, b.OldestSeconds, attrs)
		}
		return nil
	}, jobs, oldest)
	if err != nil {
		return fmt.Errorf("failed to register river backlog callback: %w", err)
	}
	return nil
}

func RegisterPoolStats(provider metric.MeterProvider, pool *pgxpool.Pool) error {
	meter := provider.Meter(meterName)
	conns, err := meter.Int64ObservableGauge("gothreads.db.pool.connections",
		metric.WithDescription("Database pool connections by state"), metric.WithUnit("{connection}"))
	if err != nil {
		return fmt.Errorf("failed to create pool connections gauge: %w", err)
	}
	maxConns, err := meter.Int64ObservableGauge("gothreads.db.pool.max_connections",
		metric.WithDescription("Database pool size limit"), metric.WithUnit("{connection}"))
	if err != nil {
		return fmt.Errorf("failed to create pool max gauge: %w", err)
	}
	waits, err := meter.Int64ObservableCounter("gothreads.db.pool.acquire_waits",
		metric.WithDescription("Acquires that had to wait for a free connection"), metric.WithUnit("{acquire}"))
	if err != nil {
		return fmt.Errorf("failed to create pool waits counter: %w", err)
	}
	waitTime, err := meter.Float64ObservableCounter("gothreads.db.pool.acquire_wait_time",
		metric.WithDescription("Total time spent waiting for a connection"), metric.WithUnit("s"))
	if err != nil {
		return fmt.Errorf("failed to create pool wait time counter: %w", err)
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s := pool.Stat()
		o.ObserveInt64(conns, int64(s.AcquiredConns()), metric.WithAttributes(attribute.String("state", "acquired")))
		o.ObserveInt64(conns, int64(s.IdleConns()), metric.WithAttributes(attribute.String("state", "idle")))
		o.ObserveInt64(conns, int64(s.ConstructingConns()), metric.WithAttributes(attribute.String("state", "constructing")))
		o.ObserveInt64(maxConns, int64(s.MaxConns()))
		o.ObserveInt64(waits, s.EmptyAcquireCount())
		o.ObserveFloat64(waitTime, s.EmptyAcquireWaitTime().Seconds())
		return nil
	}, conns, maxConns, waits, waitTime)
	if err != nil {
		return fmt.Errorf("failed to register pool stats callback: %w", err)
	}
	return nil
}

type HTTPMetrics struct {
	requests metric.Int64Counter
	duration metric.Float64Histogram
}

func NewHTTPMetrics(provider metric.MeterProvider) (*HTTPMetrics, error) {
	meter := provider.Meter(meterName)
	requests, err := meter.Int64Counter("gothreads.http.requests",
		metric.WithDescription("HTTP requests by route and status"), metric.WithUnit("{request}"))
	if err != nil {
		return nil, fmt.Errorf("failed to create http requests counter: %w", err)
	}
	duration, err := meter.Float64Histogram("gothreads.http.duration",
		metric.WithDescription("HTTP request latency by route and status"), metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10))
	if err != nil {
		return nil, fmt.Errorf("failed to create http duration histogram: %w", err)
	}
	return &HTTPMetrics{requests: requests, duration: duration}, nil
}

func (m *HTTPMetrics) Record(ctx context.Context, r *http.Request, status int, elapsed time.Duration) {
	route := r.Pattern
	if route == "" {
		route = "unmatched"
	}
	attrs := metric.WithAttributes(
		attribute.String("route", route),
		attribute.String("method", r.Method),
		attribute.Int("status", status),
	)
	m.requests.Add(ctx, 1, attrs)
	m.duration.Record(ctx, elapsed.Seconds(), attrs)
}

type AIMetrics struct {
	calls    metric.Int64Counter
	duration metric.Float64Histogram
}

func NewAIMetrics(provider metric.MeterProvider) (*AIMetrics, error) {
	meter := provider.Meter(meterName)
	calls, err := meter.Int64Counter("gothreads.ai.calls",
		metric.WithDescription("AI chat calls by model and outcome"), metric.WithUnit("{call}"))
	if err != nil {
		return nil, fmt.Errorf("failed to create ai calls counter: %w", err)
	}
	duration, err := meter.Float64Histogram("gothreads.ai.duration",
		metric.WithDescription("AI chat call latency by model and outcome"), metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.25, 0.5, 1, 2, 5, 10, 20, 30, 60, 120))
	if err != nil {
		return nil, fmt.Errorf("failed to create ai duration histogram: %w", err)
	}
	return &AIMetrics{calls: calls, duration: duration}, nil
}

func (m *AIMetrics) Record(ctx context.Context, model string, err error, elapsed time.Duration) {
	outcome := "ok"
	switch {
	case err == nil:
	case errors.Is(err, context.Canceled), errors.Is(ctx.Err(), context.Canceled):
		outcome = "cancelled"
	default:
		outcome = "error"
	}
	attrs := metric.WithAttributes(attribute.String("model", model), attribute.String("outcome", outcome))
	m.calls.Add(ctx, 1, attrs)
	m.duration.Record(ctx, elapsed.Seconds(), attrs)
}
