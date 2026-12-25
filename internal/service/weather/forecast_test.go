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

func TestUnitClient_Forecast(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		status       int
		body         string
		want         []service.DayWeather
		wantTimezone string
		wantErr      bool
	}{
		{
			name:         "daily forecast",
			status:       http.StatusOK,
			wantTimezone: "Europe/London",
			body:         `{"timezone":"Europe/London","daily":{"time":["2026-12-08","2026-12-09"],"weather_code":[61,0],"temperature_2m_max":[9.9,12],"temperature_2m_min":[6.8,4],"precipitation_probability_max":[45,5]}}`,
			want: []service.DayWeather{
				{Day: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), Weather: service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 45}},
				{Day: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Weather: service.Weather{Code: 0, TempMin: 4, TempMax: 12, PrecipChance: 5}},
			},
		},
		{
			name:   "missing precipitation probability",
			status: http.StatusOK,
			body:   `{"daily":{"time":["2026-12-08"],"weather_code":[0],"temperature_2m_max":[20],"temperature_2m_min":[12],"precipitation_probability_max":[null]}}`,
			want:   []service.DayWeather{{Day: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), Weather: service.Weather{Code: 0, TempMin: 12, TempMax: 20}}},
		},
		{
			name:   "hourly forecast grouped under its day",
			status: http.StatusOK,
			body:   `{"daily":{"time":["2026-12-08","2026-12-09"],"weather_code":[61,0],"temperature_2m_max":[9.9,12],"temperature_2m_min":[6.8,4],"precipitation_probability_max":[45,5]},"hourly":{"time":["2026-12-08T08:00","2026-12-08T18:00","2026-12-09T08:00"],"weather_code":[3,61,0],"temperature_2m":[7.2,8.4,4.1],"precipitation_probability":[10,null,0]}}`,
			want: []service.DayWeather{
				{
					Day:     time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
					Weather: service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 45},
					Hours: []service.HourWeather{
						{Time: time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC), Code: 3, Temp: 7.2, PrecipChance: 10},
						{Time: time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC), Code: 61, Temp: 8.4},
					},
				},
				{
					Day:     time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
					Weather: service.Weather{Code: 0, TempMin: 4, TempMax: 12, PrecipChance: 5},
					Hours:   []service.HourWeather{{Time: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC), Code: 0, Temp: 4.1}},
				},
			},
		},
		{
			name:   "mismatched hourly arrays are ignored",
			status: http.StatusOK,
			body:   `{"daily":{"time":["2026-12-08"],"weather_code":[0],"temperature_2m_max":[20],"temperature_2m_min":[12]},"hourly":{"time":["2026-12-08T08:00"],"weather_code":[],"temperature_2m":[14]}}`,
			want:   []service.DayWeather{{Day: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), Weather: service.Weather{Code: 0, TempMin: 12, TempMax: 20}}},
		},
		{name: "no daily data", status: http.StatusOK, body: `{"daily":{}}`, wantErr: true},
		{
			name:    "mismatched arrays",
			status:  http.StatusOK,
			body:    `{"daily":{"time":["2026-12-08","2026-12-09"],"weather_code":[0],"temperature_2m_max":[20],"temperature_2m_min":[12]}}`,
			wantErr: true,
		},
		{
			name:    "bad date",
			status:  http.StatusOK,
			body:    `{"daily":{"time":["08/12/2026"],"weather_code":[0],"temperature_2m_max":[20],"temperature_2m_min":[12]}}`,
			wantErr: true,
		},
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
				assert.Equal(t, "16", q.Get("forecast_days"))
				assert.Equal(t, "weather_code,temperature_2m,precipitation_probability", q.Get("hourly"))
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)

			client := weather.NewClient(weather.NewClientInput{ForecastURL: srv.URL})
			got, err := client.Forecast(t.Context(), 51.50853, -0.12574)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Days)
			assert.Equal(t, tt.wantTimezone, got.Timezone)
		})
	}
}

func TestUnitClient_ForecastCache(t *testing.T) {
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

	_, err := client.Forecast(t.Context(), 51.5085, -0.1257)
	require.NoError(t, err)
	_, err = client.Forecast(t.Context(), 51.5085, -0.1257)
	require.NoError(t, err)
	assert.Equal(t, int32(1), calls.Load(), "second call within TTL is cached")

	_, err = client.Forecast(t.Context(), 48.8534, 2.3488)
	require.NoError(t, err)
	assert.Equal(t, int32(2), calls.Load(), "other location is fetched")

	now = now.Add(31 * time.Minute)
	_, err = client.Forecast(t.Context(), 51.5085, -0.1257)
	require.NoError(t, err)
	assert.Equal(t, int32(3), calls.Load(), "expired entry is refetched")
}
