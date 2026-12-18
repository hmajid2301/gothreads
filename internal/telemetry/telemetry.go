package telemetry

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

const meterName = "gothreads"

type SetupInput struct {
	Endpoint string
	Interval time.Duration
	Version  string
}

type Stop func(context.Context) error

func Setup(ctx context.Context, in SetupInput) (metric.MeterProvider, Stop, error) {
	if in.Endpoint == "" {
		return noop.NewMeterProvider(), func(context.Context) error { return nil }, nil
	}
	exporter, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(in.Endpoint))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create otlp metric exporter: %w", err)
	}
	res, err := appResource(in.Version)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build otel resource: %w", err)
	}
	provider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter, sdkmetric.WithInterval(in.Interval))),
	)
	otel.SetMeterProvider(provider)
	if err := runtime.Start(runtime.WithMeterProvider(provider)); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("failed to start runtime metrics: %w", err), provider.Shutdown(ctx))
	}
	return provider, provider.Shutdown, nil
}

func appResource(version string) (*resource.Resource, error) {
	return resource.Merge(resource.Default(), resource.NewWithAttributes(semconv.SchemaURL,
		semconv.ServiceName(meterName),
		semconv.ServiceVersion(version),
	))
}
