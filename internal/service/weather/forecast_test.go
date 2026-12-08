package weather_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/weather"
)

func TestUnitClient_Today(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		want    service.Weather
		wantErr bool
	}{
		{
			name:   "today's forecast",
			status: http.StatusOK,
			body:   `{"daily":{"time":["2026-12-08"],"weather_code":[61],"temperature_2m_max":[9.9],"temperature_2m_min":[6.8],"precipitation_probability_max":[45]}}`,
			want:   service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 45},
		},
		{
			name:   "missing precipitation probability",
			status: http.StatusOK,
			body:   `{"daily":{"time":["2026-12-08"],"weather_code":[0],"temperature_2m_max":[20],"temperature_2m_min":[12],"precipitation_probability_max":[null]}}`,
			want:   service.Weather{Code: 0, TempMin: 12, TempMax: 20},
		},
		{name: "no daily data", status: http.StatusOK, body: `{"daily":{}}`, wantErr: true},
		{name: "upstream error", status: http.StatusBadGateway, body: `{}`, wantErr: true},
		{name: "bad json", status: http.StatusOK, body: `{`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/forecast", r.URL.Path)
				q := r.URL.Query()
				assert.Equal(t, "51.5085", q.Get("latitude"))
				assert.Equal(t, "-0.1257", q.Get("longitude"))
				assert.Equal(t, "auto", q.Get("timezone"))
				assert.Equal(t, "1", q.Get("forecast_days"))
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)

			client := weather.NewClient(weather.NewClientInput{ForecastURL: srv.URL})
			got, err := client.Today(t.Context(), 51.50853, -0.12574)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitClient_TodayCache(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"daily":{"time":["2026-12-08"],"weather_code":[3],"temperature_2m_max":[9],"temperature_2m_min":[5],"precipitation_probability_max":[10]}}`))
	}))
	t.Cleanup(srv.Close)

	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	client := weather.NewClient(weather.NewClientInput{
		ForecastURL: srv.URL,
		CacheTTL:    30 * time.Minute,
		Now:         func() time.Time { return now },
	})

	_, err := client.Today(t.Context(), 51.5085, -0.1257)
	require.NoError(t, err)
	_, err = client.Today(t.Context(), 51.5085, -0.1257)
	require.NoError(t, err)
	assert.Equal(t, int32(1), calls.Load(), "second call within TTL is cached")

	_, err = client.Today(t.Context(), 48.8534, 2.3488)
	require.NoError(t, err)
	assert.Equal(t, int32(2), calls.Load(), "other location is fetched")

	now = now.Add(31 * time.Minute)
	_, err = client.Today(t.Context(), 51.5085, -0.1257)
	require.NoError(t, err)
	assert.Equal(t, int32(3), calls.Load(), "expired entry is refetched")
}
