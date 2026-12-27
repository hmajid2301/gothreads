package telemetry_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"gothreads/internal/service"
	"gothreads/internal/telemetry"
)

func TestUnitWeatherHistoryMetrics(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	tests := []struct {
		name          string
		events        []service.WeatherHistoryEvent
		backlogs      []service.WeatherBacklog
		wantEvents    map[string]int64
		wantExhausted map[string]int64
		wantOldest    []int64
	}{
		{name: "nothing recorded yet", wantEvents: map[string]int64{}, wantExhausted: map[string]int64{}},
		{
			name: "exhausted batches get their own counter",
			events: []service.WeatherHistoryEvent{
				{Name: "filled_dates", Source: "open_meteo_archive", Count: 3},
				{Name: "exhausted_batches", Source: "open_meteo_archive", Count: 1},
			},
			wantEvents:    map[string]int64{"filled_dates/open_meteo_archive": 3},
			wantExhausted: map[string]int64{"open_meteo_archive": 1},
		},
		{
			name: "oldest missing day is the maximum across users of the latest sweep",
			backlogs: []service.WeatherBacklog{
				{Tick: tick.AddDate(0, 0, -1), OldestMissingDays: 900},
				{Tick: tick, OldestMissingDays: 30},
				{Tick: tick, OldestMissingDays: 400},
				{Tick: tick, OldestMissingDays: 2},
				{Tick: tick.AddDate(0, 0, -1), OldestMissingDays: 1000},
			},
			wantEvents:    map[string]int64{},
			wantExhausted: map[string]int64{},
			wantOldest:    []int64{400},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			reader := sdkmetric.NewManualReader()
			metrics, err := telemetry.NewWeatherHistoryMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
			require.NoError(t, err)

			for _, e := range tt.events {
				metrics.RecordWeatherHistory(t.Context(), e)
			}
			for _, b := range tt.backlogs {
				metrics.RecordWeatherBacklog(t.Context(), b)
			}

			rm := collect(t, reader)
			assert.Equal(t, tt.wantEvents, counterByAttrs(rm, "gothreads.weather_history.events", "event", "source"))
			assert.Equal(t, tt.wantExhausted, counterByAttrs(rm, "gothreads.weather_history.exhausted_batches", "source"))
			var oldest []int64
			if m, ok := find(rm, "gothreads.weather_history.oldest_missing_day_age"); ok {
				for _, dp := range m.Data.(metricdata.Gauge[int64]).DataPoints {
					oldest = append(oldest, dp.Value)
				}
			}
			assert.Equal(t, tt.wantOldest, oldest)
		})
	}
}
