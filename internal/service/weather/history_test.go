package weather_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/weather"
)

func TestUnitHistoryClient_Request(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		source   service.WeatherSource
		apiKey   string
		wantPath string
		wantKey  string
	}{
		{name: "recent past uses forecast", source: service.WeatherPastForecast, wantPath: "/forecast/v1/forecast"},
		{name: "older uses archive", source: service.WeatherArchive, wantPath: "/archive/v1/archive"},
		{name: "api key is sent", source: service.WeatherArchive, apiKey: "secret", wantPath: "/archive/v1/archive", wantKey: "secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got *http.Request
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				_, _ = fmt.Fprint(w, historyBody(`["2026-12-18"]`, `[2.0]`, `[9.0]`, `[4.1]`, `[61]`))
			}))
			t.Cleanup(srv.Close)
			client := weather.NewHistoryClient(weather.HistoryClientInput{
				ForecastURL: fmt.Sprintf("%s/forecast/", srv.URL), ArchiveURL: fmt.Sprintf("%s/archive", srv.URL), APIKey: tt.apiKey,
			})

			resp, err := client.History(t.Context(), service.WeatherHistoryRequest{
				Latitude: 0, Longitude: -0.1276, From: day(18), Through: day(18), Source: tt.source,
			})
			require.NoError(t, err)

			assert.Equal(t, tt.wantPath, got.URL.Path)
			assert.Equal(t, url.Values{
				"latitude": {"0"}, "longitude": {"-0.1276"}, "start_date": {"2026-12-18"}, "end_date": {"2026-12-18"},
				"timezone": {"auto"}, "daily": {"temperature_2m_min,temperature_2m_max,precipitation_sum,weather_code"},
				"temperature_unit": {"celsius"}, "precipitation_unit": {"mm"}, "timeformat": {"iso8601"},
			}, withoutKey(got.URL.Query()))
			assert.Equal(t, tt.wantKey, got.URL.Query().Get("apikey"))
			assert.Equal(t, "Europe/London", resp.Zone.String())
			reading := resp.Days[day(18)]
			require.NotNil(t, reading.TempMinC)
			assert.InDelta(t, 2.0, *reading.TempMinC, 0)
			assert.InDelta(t, 9.0, *reading.TempMaxC, 0)
			assert.InDelta(t, 4.1, *reading.PrecipitationMM, 0)
			assert.Equal(t, 61, *reading.WeatherCode)
		})
	}
}

func TestUnitHistoryClient_Decode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    string
		wantErr string
		check   func(t *testing.T, resp service.WeatherHistoryResponse)
	}{
		{
			name: "valid zero is kept and null stays missing",
			body: historyBody(`["2026-12-18","2026-12-19"]`, `[0,null]`, `[0,3]`, `[0,1]`, `[0,61]`),
			check: func(t *testing.T, resp service.WeatherHistoryResponse) {
				t.Helper()
				zero := resp.Days[day(18)]
				require.NotNil(t, zero.TempMinC)
				assert.Zero(t, *zero.TempMinC)
				assert.Zero(t, *zero.PrecipitationMM)
				assert.Equal(t, 0, *zero.WeatherCode)
				assert.Nil(t, resp.Days[day(19)].TempMinC)
			},
		},
		{
			name: "missing requested day is absent",
			body: historyBody(`["2026-12-19"]`, `[1]`, `[3]`, `[0]`, `[3]`),
			check: func(t *testing.T, resp service.WeatherHistoryResponse) {
				t.Helper()
				assert.NotContains(t, resp.Days, day(18))
				assert.Contains(t, resp.Days, day(19))
			},
		},
		{name: "array mismatch", body: historyBody(`["2026-12-18"]`, `[1,2]`, `[3]`, `[0]`, `[3]`), wantErr: "differ in length"},
		{name: "duplicate date", body: historyBody(`["2026-12-18","2026-12-18"]`, `[1,1]`, `[3,3]`, `[0,0]`, `[3,3]`), wantErr: "duplicate date"},
		{name: "out of range date", body: historyBody(`["2026-12-20"]`, `[1]`, `[3]`, `[0]`, `[3]`), wantErr: "unrequested date"},
		{name: "invalid date", body: historyBody(`["18/12/2026"]`, `[1]`, `[3]`, `[0]`, `[3]`), wantErr: "invalid date"},
		{name: "wrong units", body: strings.Replace(historyBody(`["2026-12-18"]`, `[1]`, `[3]`, `[0]`, `[3]`), `"°C"`, `"°F"`, 1), wantErr: "unexpected units"},
		{name: "unusable timezone", body: strings.Replace(historyBody(`["2026-12-18"]`, `[1]`, `[3]`, `[0]`, `[3]`), "Europe/London", "Mars/Base", 1), wantErr: "unusable timezone"},
		{name: "body too large", body: fmt.Sprintf(`{"pad":"%s"}`, strings.Repeat("x", 300<<10)), wantErr: "body too large"},
		{name: "malformed json", body: `{"daily":`, wantErr: "failed to decode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := newHistoryClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, tt.body) })

			resp, err := client.History(t.Context(), service.WeatherHistoryRequest{From: day(18), Through: day(19), Source: service.WeatherArchive})

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.NotContains(t, err.Error(), "Mars", "the provider's zone name is coarse location")
				return
			}
			require.NoError(t, err)
			tt.check(t, resp)
		})
	}
}

func TestUnitHistoryClient_Status(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		status     int
		retryAfter string
		want       time.Time
	}{
		{name: "429 delta seconds", status: http.StatusTooManyRequests, retryAfter: "120", want: now.Add(2 * time.Minute)},
		{name: "429 http date", status: http.StatusTooManyRequests, retryAfter: "Sun, 27 Dec 2026 13:00:00 GMT", want: now.Add(time.Hour)},
		{name: "429 without header", status: http.StatusTooManyRequests},
		{name: "400", status: http.StatusBadRequest},
		{name: "503", status: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.retryAfter != "" {
					w.Header().Set("Retry-After", tt.retryAfter)
				}
				w.WriteHeader(tt.status)
			}))
			t.Cleanup(srv.Close)
			client := weather.NewHistoryClient(weather.HistoryClientInput{ForecastURL: srv.URL, ArchiveURL: srv.URL, APIKey: "secret", Now: func() time.Time { return now }})

			_, err := client.History(t.Context(), service.WeatherHistoryRequest{From: day(18), Through: day(18)})

			var statusErr *service.WeatherHistoryStatusError
			require.ErrorAs(t, err, &statusErr)
			assert.Equal(t, tt.status, statusErr.Status)
			assert.True(t, tt.want.Equal(statusErr.RetryAfter), "retry after %s", statusErr.RetryAfter)
			assert.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestUnitHistoryClient_ErrorsHideURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "redirect refused", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.invalid/elsewhere", http.StatusFound)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(tt.handler)
			t.Cleanup(srv.Close)
			client := weather.NewHistoryClient(weather.HistoryClientInput{ForecastURL: srv.URL, ArchiveURL: srv.URL, APIKey: "secret"})

			_, err := client.History(t.Context(), service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.1, From: day(18), Through: day(18)})

			require.Error(t, err)
			assert.NotContains(t, err.Error(), "secret")
			assert.NotContains(t, err.Error(), "51.5")
			assert.NotContains(t, err.Error(), srv.URL)
		})
	}

	_, err := weather.NewHistoryClient(weather.HistoryClientInput{}).History(t.Context(), service.WeatherHistoryRequest{From: day(1), Through: day(15)})
	require.ErrorContains(t, err, "invalid date span")
}

func TestUnitHistoryClient_Timezone(t *testing.T) {
	t.Parallel()

	var got url.Values
	client := newHistoryClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_, _ = fmt.Fprint(w, `{"timezone":"Asia/Tokyo"}`)
	})

	zone, err := client.Timezone(t.Context(), service.WeatherCoordinates{Latitude: 35.68, Longitude: 139.69})
	require.NoError(t, err)

	assert.Equal(t, "Asia/Tokyo", zone.String())
	assert.Equal(t, url.Values{"latitude": {"35.68"}, "longitude": {"139.69"}, "timezone": {"auto"}, "forecast_days": {"1"}, "daily": {"temperature_2m_max"}}, got)
}

func newHistoryClient(t *testing.T, handler http.HandlerFunc) *weather.HistoryClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return weather.NewHistoryClient(weather.HistoryClientInput{ForecastURL: srv.URL, ArchiveURL: srv.URL})
}

func historyBody(times, minC, maxC, precip, codes string) string {
	return fmt.Sprintf(`{"timezone":"Europe/London","daily_units":{"time":"iso8601","temperature_2m_min":"°C","temperature_2m_max":"°C","precipitation_sum":"mm","weather_code":"wmo code"},"daily":{"time":%s,"temperature_2m_min":%s,"temperature_2m_max":%s,"precipitation_sum":%s,"weather_code":%s}}`, times, minC, maxC, precip, codes)
}

func day(d int) time.Time {
	return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC)
}

func withoutKey(v url.Values) url.Values {
	v.Del("apikey")
	return v
}
