package telemetry_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"gothreads/internal/telemetry"
)

func TestUnitRiverBacklogMetrics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		backlog  []telemetry.QueueBacklog
		err      error
		wantJobs map[string]int64
		wantAge  map[string]float64
	}{
		{
			name: "gauges per queue and state",
			backlog: []telemetry.QueueBacklog{
				{Queue: "ai", State: "available", Jobs: 4, OldestSeconds: 90},
				{Queue: "default", State: "running", Jobs: 1, OldestSeconds: 2},
			},
			wantJobs: map[string]int64{"ai/available": 4, "default/running": 1},
			wantAge:  map[string]float64{"ai/available": 90, "default/running": 2},
		},
		{name: "read error records nothing", err: errors.New("db down"), wantJobs: map[string]int64{}, wantAge: map[string]float64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reader := sdkmetric.NewManualReader()
			provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			require.NoError(t, telemetry.RegisterRiverBacklog(provider, backlogFunc(func(context.Context) ([]telemetry.QueueBacklog, error) {
				return tt.backlog, tt.err
			}), logger))

			rm := collect(t, reader)
			assert.Equal(t, tt.wantJobs, gaugeByQueueState[int64](rm, "gothreads.river.backlog"))
			assert.Equal(t, tt.wantAge, gaugeByQueueState[float64](rm, "gothreads.river.oldest_job_age"))
		})
	}
}

func TestUnitHTTPMetrics(t *testing.T) {
	t.Parallel()

	reader := sdkmetric.NewManualReader()
	m, err := telemetry.NewHTTPMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(http.ResponseWriter, *http.Request) {})
	req := httptest.NewRequest(http.MethodGet, "/items/123", nil)
	mux.ServeHTTP(httptest.NewRecorder(), req)
	m.Record(t.Context(), req, http.StatusOK, 20*time.Millisecond)
	m.Record(t.Context(), httptest.NewRequest(http.MethodGet, "/nope", nil), http.StatusNotFound, time.Millisecond)

	counts := counterByAttrs(collect(t, reader), "gothreads.http.requests", "route", "status")
	assert.Equal(t, map[string]int64{"GET /items/{id}/200": 1, "unmatched/404": 1}, counts, "routes use the pattern, not the raw path")
}

func TestUnitAIMetrics(t *testing.T) {
	t.Parallel()

	reader := sdkmetric.NewManualReader()
	m, err := telemetry.NewAIMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	require.NoError(t, err)

	m.Record(t.Context(), "vision", nil, time.Second)
	m.Record(t.Context(), "vision", errors.New("410"), time.Second)
	m.Record(t.Context(), "text", nil, time.Second)
	cause := errors.New("River cancelled the job")
	cancelledCtx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	m.Record(cancelledCtx, "text", cause, time.Second)
	m.Record(t.Context(), "vision", context.Canceled, time.Second)

	counts := counterByAttrs(collect(t, reader), "gothreads.ai.calls", "model", "outcome")
	assert.Equal(t, map[string]int64{"vision/ok": 1, "vision/error": 1, "vision/cancelled": 1, "text/ok": 1, "text/cancelled": 1}, counts)
}

func TestUnitSetupWithoutEndpointIsNoop(t *testing.T) {
	t.Parallel()

	provider, stop, err := telemetry.Setup(t.Context(), telemetry.SetupInput{})
	require.NoError(t, err)
	require.NotNil(t, provider)
	require.NoError(t, stop(t.Context()))
}

type backlogFunc func(context.Context) ([]telemetry.QueueBacklog, error)

func (f backlogFunc) Backlog(ctx context.Context) ([]telemetry.QueueBacklog, error) { return f(ctx) }

func collect(t *testing.T, reader *sdkmetric.ManualReader) metricdata.ResourceMetrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &rm))
	return rm
}

func find(rm metricdata.ResourceMetrics, name string) (metricdata.Metrics, bool) {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
}

func key(set attribute.Set, names ...string) string {
	out := ""
	for i, n := range names {
		v, _ := set.Value(attribute.Key(n))
		if i > 0 {
			out += "/"
		}
		out += v.String()
	}
	return out
}

func gaugeByQueueState[N int64 | float64](rm metricdata.ResourceMetrics, name string) map[string]N {
	out := map[string]N{}
	m, ok := find(rm, name)
	if !ok {
		return out
	}
	if g, ok := m.Data.(metricdata.Gauge[N]); ok {
		for _, dp := range g.DataPoints {
			out[key(dp.Attributes, "queue", "state")] = dp.Value
		}
	}
	return out
}

func counterByAttrs(rm metricdata.ResourceMetrics, name string, names ...string) map[string]int64 {
	out := map[string]int64{}
	m, ok := find(rm, name)
	if !ok {
		return out
	}
	if s, ok := m.Data.(metricdata.Sum[int64]); ok {
		for _, dp := range s.DataPoints {
			out[key(dp.Attributes, names...)] = dp.Value
		}
	}
	return out
}
