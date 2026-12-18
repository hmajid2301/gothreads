package telemetry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/processors/minsev"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

type LoggerInput struct {
	Output   io.Writer
	Level    slog.Level
	Endpoint string
	Version  string
}

func NewLogger(ctx context.Context, in LoggerInput) (*slog.Logger, Stop, error) {
	stdout := slog.NewTextHandler(in.Output, &slog.HandlerOptions{Level: in.Level})
	if in.Endpoint == "" {
		return slog.New(stdout), func(context.Context) error { return nil }, nil
	}

	endpoint, err := url.Parse(in.Endpoint)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse OTLP logs endpoint: %w", err)
	}
	if endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return nil, nil, errors.New("OTLP logs endpoint must be an absolute HTTP or HTTPS URL")
	}

	res, err := appResource(in.Version)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build OTLP logs resource: %w", err)
	}
	exporter, err := otlploghttp.New(ctx, otlploghttp.WithEndpointURL(in.Endpoint))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create OTLP logs exporter: %w", err)
	}

	const severityOffset = slog.Level(minsev.SeverityInfo) - slog.LevelInfo
	provider := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(minsev.NewLogProcessor(sdklog.NewBatchProcessor(exporter), minsev.Severity(in.Level+severityOffset))),
	)
	otelHandler := otelslog.NewHandler(meterName, otelslog.WithLoggerProvider(provider))
	return slog.New(slog.NewMultiHandler(stdout, otelHandler)), provider.Shutdown, nil
}
