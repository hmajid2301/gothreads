package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/weather"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

// Not parallel: smocker answers with the newest matching mock, so another test's catch-all
// /v1/forecast mock registered mid-run could answer these past-date requests.
func TestE2EWeatherHistoryCollection(t *testing.T) {
	email := uniqueEmail("weather-history@example.com")
	setupTestWithLogin(t, email)
	seedItem(t, email, "grey-tee")
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	require.NoError(t, store.NewSettingsStore(db.New(seedPool)).SetLocation(ctx, user.ID, &service.Location{Name: "London", Latitude: 51.50853, Longitude: -0.12574}))
	for _, day := range []string{"2026-11-02", "2026-11-03", "2026-11-11", "2026-12-23"} {
		logWear(t, email, mustDay(t, day))
	}
	_, err := seedPool.Exec(ctx, `INSERT INTO trips (user_id, destination, depart_on, return_on, bag, latitude, longitude) VALUES ($1, 'Paris', '2026-11-10', '2026-11-12', 'carry_on', 48.85, 2.35)`, user.ID)
	require.NoError(t, err)
	registerSmockerMocks(t, weatherHistoryMocks())
	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)

	runWeatherHistory(t, user.ID.String(), tick)

	got, err := service.NewRecordedWeatherService(store.NewDayWeatherStore(seedPool)).ByRange(ctx, service.WeatherRangeInput{UserID: user.ID, From: mustDay(t, "2026-11-01"), Through: mustDay(t, "2026-12-26")})
	require.NoError(t, err)
	rows := map[string]string{}
	for day, w := range got {
		rows[day.Format(time.DateOnly)] = fmt.Sprintf("%s/%s/%s/%s/%.0f", w.LocationBasis, w.Source, w.LocationName, w.Timezone, w.TempMaxC)
	}
	assert.Equal(t, map[string]string{
		"2026-11-02": "home_assumed/open_meteo_archive/London/Europe/London/9",
		"2026-11-11": "trip/open_meteo_archive/Paris/Europe/Paris/14",
		"2026-12-23": "home_assumed/open_meteo_past_forecast/London/Europe/London/7",
		"2026-12-24": "home_assumed/open_meteo_past_forecast/London/Europe/London/6",
		"2026-12-25": "home_assumed/open_meteo_past_forecast/London/Europe/London/6",
		"2026-12-26": "home_daily/open_meteo_past_forecast/London/Europe/London/6",
	}, rows, "the null archive day stays blank")
	home, err := store.NewWeatherHistoryStore(seedPool).WeatherHome(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Europe/London", home.Timezone, "the legacy blank zone was filled from the provider")

	runWeatherHistory(t, user.ID.String(), tick)
}

func runWeatherHistory(t *testing.T, userID string, tick time.Time) {
	t.Helper()
	historyStore := store.NewWeatherHistoryStore(seedPool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	smocker := smockerURL("")
	svc := service.NewWeatherHistoryService(service.NewWeatherHistoryServiceInput{
		Logger: logger, Store: historyStore,
		Config:   service.WeatherHistoryConfig{Enabled: true, MinInterval: time.Millisecond, Secret: []byte("e2e-weather-history-secret")},
		Provider: weather.NewHistoryClient(weather.HistoryClientInput{ForecastURL: smocker, ArchiveURL: smocker}),
		Now:      func() time.Time { return tick.Add(time.Minute) },
		Jitter:   func(time.Duration) time.Duration { return 0 },
	})
	queue := &inlineJobs{}
	handler := jobs.NewJobHandler()
	handler.Register(service.WeatherHistoryUserJobKind, &jobprocessors.WeatherHistoryUser{Svc: svc, Queue: queue, Logger: logger})
	handler.Register(service.WeatherHistoryFetchJobKind, &jobprocessors.WeatherHistoryFetch{Svc: svc, Logger: logger})
	_, err := queue.Enqueue(t.Context(), storequeue.EnqueueInput{Kind: service.WeatherHistoryUserJobKind, UserID: userID, Payload: map[string]any{"tick": tick}})
	require.NoError(t, err)

	for len(queue.pending) > 0 {
		job := queue.pending[0]
		queue.pending = queue.pending[1:]
		ctx := service.ContextWithJobAttempt(t.Context(), service.JobAttempt{Attempt: 1, MaxAttempts: 1, CreatedAt: tick})
		err := handler.Work(ctx, job)
		var snooze *rivertype.JobSnoozeError
		if errors.As(err, &snooze) {
			time.Sleep(snooze.Duration)
			queue.pending = append(queue.pending, job)
			continue
		}
		require.NoError(t, err, "weather job %s", job.JobKind)
	}
}

type inlineJobs struct {
	pending []storequeue.JobArgs
}

func (q *inlineJobs) Enqueue(_ context.Context, in storequeue.EnqueueInput) (storequeue.EnqueueResult, error) {
	payload, err := json.Marshal(in.Payload)
	if err != nil {
		return storequeue.EnqueueResult{}, err
	}
	q.pending = append(q.pending, storequeue.JobArgs{JobKind: in.Kind, UserID: in.UserID, Payload: payload, DedupKey: in.DedupKey})
	return storequeue.EnqueueResult{}, nil
}

func mustDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	require.NoError(t, err)
	return d
}

func weatherHistoryMocks() string {
	type day struct {
		date      string
		min, max  string
		rain, wmo string
	}
	mock := func(path string, query map[string]string, zone string, days ...day) string {
		var params, times, mins, maxs, rains, codes []string
		for k, v := range query {
			params = append(params, fmt.Sprintf("      %s: %q", k, v))
		}
		for _, d := range days {
			times, mins, maxs, rains, codes = append(times, fmt.Sprintf("%q", d.date)), append(mins, d.min), append(maxs, d.max), append(rains, d.rain), append(codes, d.wmo)
		}
		return fmt.Sprintf(`
- request:
    method: GET
    path: %s
    query_params:
%s
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"timezone":%q,"daily_units":{"time":"iso8601","temperature_2m_min":"°C","temperature_2m_max":"°C","precipitation_sum":"mm","weather_code":"wmo code"},"daily":{"time":[%s],"temperature_2m_min":[%s],"temperature_2m_max":[%s],"precipitation_sum":[%s],"weather_code":[%s]}}
`, path, strings.Join(params, "\n"), zone, strings.Join(times, ","), strings.Join(mins, ","), strings.Join(maxs, ","), strings.Join(rains, ","), strings.Join(codes, ","))
	}
	london := func(start, end string) map[string]string {
		return map[string]string{"latitude": "51.50853", "start_date": start, "end_date": end}
	}
	return strings.Join([]string{
		mock("/v1/forecast", map[string]string{"latitude": "51.50853", "forecast_days": "1"}, "Europe/London", day{"2026-12-27", "2", "6", "0", "3"}),
		mock("/v1/forecast", london("2026-12-24", "2026-12-26"), "Europe/London",
			day{"2026-12-24", "1", "6", "0", "3"}, day{"2026-12-25", "0.5", "5.8", "0", "1"}, day{"2026-12-26", "2", "6.2", "3.1", "61"}),
		mock("/v1/forecast", london("2026-12-23", "2026-12-23"), "Europe/London", day{"2026-12-23", "3", "7", "0.4", "2"}),
		mock("/v1/archive", london("2026-11-02", "2026-11-03"), "Europe/London", day{"2026-11-02", "4", "9", "4.1", "61"}, day{"2026-11-03", "null", "10", "0", "3"}),
		mock("/v1/archive", map[string]string{"latitude": "48.85", "start_date": "2026-11-11", "end_date": "2026-11-11"}, "Europe/Paris", day{"2026-11-11", "8", "14", "0", "1"}),
	}, "")
}
