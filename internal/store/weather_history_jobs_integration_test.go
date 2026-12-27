package store_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/weather"
	"gothreads/internal/store"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationWeatherHistoryJobs_FanOutReplayAndRestart(t *testing.T) {
	t.Parallel()

	env := setupWeatherHistory(t)
	for _, day := range []string{"2025-01-03", "2025-06-10", "2026-12-25"} {
		env.wear(t, env.userID, day)
	}
	env.exec(t, `INSERT INTO trips (user_id, destination, depart_on, return_on, bag, latitude, longitude) VALUES ($1, 'Paris', '2025-06-09', '2025-06-11', 'carry_on', 48.85, 2.35)`, env.userID)
	provider := newFakeOpenMeteo(t)
	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	w := newWeatherWorkers(t, weatherWorkersInput{pool: env.pool, providerURL: provider.url, now: tick.Add(time.Minute), interval: time.Second})

	first := w.start(t)
	w.enqueueSweep(t, tick, "first")
	require.Eventually(t, func() bool { return len(provider.requests()) >= 1 }, 30*time.Second, 20*time.Millisecond)
	first.stop(t)
	require.Less(t, len(provider.requests()), 3, "the restart happens mid-backfill")

	second := w.start(t)
	w.waitIdle(t)

	assert.ElementsMatch(t, []string{
		"forecast:51.5,-0.12:2026-12-24..2026-12-26",
		"archive:51.5,-0.12:2025-01-03..2025-01-03",
		"archive:48.85,2.35:2025-06-10..2025-06-10",
	}, provider.requests(), "each location group is requested once across the restart")
	assert.Equal(t, map[string]string{
		"2025-01-03": "home_assumed/open_meteo_archive/London/Europe/London",
		"2025-06-10": "trip/open_meteo_archive/Paris/Europe/Paris",
		"2026-12-24": "home_assumed/open_meteo_past_forecast/London/Europe/London",
		"2026-12-25": "home_assumed/open_meteo_past_forecast/London/Europe/London",
		"2026-12-26": "home_daily/open_meteo_past_forecast/London/Europe/London",
	}, env.weatherRows(t))
	fetches := w.jobCount(t, service.WeatherHistoryFetchJobKind)
	assert.Equal(t, 3, fetches)
	assert.Zero(t, w.argsMatching(t, `51\.5|48\.85|London|Paris`), "job args carry no coordinates or place names")

	w.enqueueSweep(t, tick, "replay")
	w.enqueueUser(t, env.userID.String(), tick, "replay")
	w.waitIdle(t)

	assert.Len(t, provider.requests(), 3, "replaying the fan-out asks for nothing new")
	assert.Equal(t, fetches, w.jobCount(t, service.WeatherHistoryFetchJobKind))
	second.stop(t)
}

func TestIntegrationWeatherHistoryJobs_ImportThenSweepRebuilds(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	ctx := authContext(t.Context(), userID)
	provider := newFakeOpenMeteo(t)
	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	w := newWeatherWorkers(t, weatherWorkersInput{pool: env.pool, providerURL: provider.url, now: tick.Add(time.Minute), interval: time.Millisecond})
	w.start(t)
	w.enqueueUser(t, userID.String(), tick, "before")
	w.waitIdle(t)
	require.Contains(t, provider.requests(), "archive:-36.85,174.76:2026-12-01..2026-12-01")
	require.Equal(t, 1, countDay(t, env.owner, userID, "2026-12-01"))
	fetchesBefore := w.jobCount(t, service.WeatherHistoryFetchJobKind)
	requestsBefore := len(provider.requests())
	export, err := env.exports.Export(ctx)
	require.NoError(t, err)

	require.NoError(t, env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)}))
	require.Zero(t, countDay(t, env.owner, userID, "2026-12-01"))
	w.enqueueUser(t, userID.String(), tick.Add(time.Hour), "after")
	w.waitIdle(t)

	assert.Greater(t, w.jobCount(t, service.WeatherHistoryFetchJobKind), fetchesBefore, "the post-import sweep enqueues fresh fetch jobs")
	assert.Contains(t, provider.requests()[requestsBefore:], "archive:-36.85,174.76:2026-12-01..2026-12-01", "the same-location restore is fetched again")
	assert.Equal(t, 1, countDay(t, env.owner, userID, "2026-12-01"), "restored history is rebuilt")
}

func TestIntegrationWeatherHistory_ImportRacesSave(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	ctx := authContext(t.Context(), userID)
	weatherStore := store.NewWeatherHistoryStore(env.pool)
	export, err := env.exports.Export(ctx)
	require.NoError(t, err)

	for range 8 {
		home, err := weatherStore.WeatherHome(ctx)
		require.NoError(t, err)
		row := service.RecordedWeather{
			UserID: userID, Day: wday("2026-12-01"), TempMinC: 12, TempMaxC: 19, PrecipitationMM: 0, WeatherCode: 1,
			Latitude: *home.Latitude, Longitude: *home.Longitude, Timezone: "Pacific/Auckland", LocationName: home.Name,
			LocationBasis: service.WeatherHomeAssumed, Source: service.WeatherArchive,
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			assert.NoError(t, env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)}))
		}()
		go func() {
			defer wg.Done()
			_, err := weatherStore.SaveWeather(ctx, service.WeatherSave{
				Generation: home.Generation, DailyDay: wday("2026-12-26"),
				Window: service.WeatherWindow{From: row.Day, Through: row.Day}, Rows: []service.RecordedWeather{row},
			})
			assert.NoError(t, err)
		}()
		wg.Wait()

		assert.Zero(t, countRows(t, env.owner, "day_weather", userID), "a save that read before the import never survives it")
	}
}

type weatherWorkersInput struct {
	pool        *pgxpool.Pool
	providerURL string
	now         time.Time
	interval    time.Duration
}

type weatherWorkers struct {
	in      weatherWorkersInput
	queue   *storequeue.Store
	handler *jobs.JobHandler
	owner   *pgxpool.Pool
}

type runningWorker struct {
	stop func(t *testing.T)
}

func newWeatherWorkers(t *testing.T, in weatherWorkersInput) *weatherWorkers {
	t.Helper()
	queue, err := storequeue.New(in.pool)
	require.NoError(t, err)
	historyStore := store.NewWeatherHistoryStore(in.pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := service.NewWeatherHistoryService(service.NewWeatherHistoryServiceInput{
		Logger: logger, Store: historyStore,
		Config:   service.WeatherHistoryConfig{Enabled: true, MinInterval: in.interval, Secret: []byte("integration-secret")},
		Provider: weather.NewHistoryClient(weather.HistoryClientInput{ForecastURL: in.providerURL, ArchiveURL: in.providerURL}),
		Now:      func() time.Time { return in.now },
		Jitter:   func(time.Duration) time.Duration { return 0 },
	})
	now := time.Now
	handler := jobs.NewJobHandler()
	handler.RegisterSystem(service.WeatherHistorySweepJobKind, &jobprocessors.WeatherHistorySweep{Svc: svc, Users: historyStore, Queue: queue, Logger: logger})
	handler.Register(service.WeatherHistoryUserJobKind, &jobprocessors.WeatherHistoryUser{Svc: svc, Queue: queue, Logger: logger, Now: now})
	handler.Register(service.WeatherHistoryFetchJobKind, &jobprocessors.WeatherHistoryFetch{Svc: svc, Logger: logger, Now: now})
	return &weatherWorkers{in: in, queue: queue, handler: handler, owner: gothreadstest.OwnerPool(t, in.pool)}
}

func (w *weatherWorkers) start(t *testing.T) runningWorker {
	t.Helper()
	client, err := jobs.NewWorkerClient(w.in.pool, w.handler, jobs.WorkerConfig{ExtraQueues: map[string]int{service.WeatherHistoryQueue: 1}})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, client.Start(ctx))
	var once sync.Once
	stop := func(t *testing.T) {
		once.Do(func() {
			stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 15*time.Second)
			defer stopCancel()
			assert.NoError(t, client.Stop(stopCtx))
			cancel()
		})
	}
	t.Cleanup(func() { stop(t) })
	return runningWorker{stop: stop}
}

func (w *weatherWorkers) enqueueSweep(t *testing.T, tick time.Time, dedup string) {
	t.Helper()
	_, err := w.queue.Enqueue(t.Context(), storequeue.EnqueueInput{
		Kind: service.WeatherHistorySweepJobKind, Payload: map[string]any{"tick": tick}, DedupKey: dedup,
		Options: storequeue.EnqueueOptions{Queue: service.WeatherHistoryQueue},
	})
	require.NoError(t, err)
}

func (w *weatherWorkers) enqueueUser(t *testing.T, userID string, tick time.Time, dedup string) {
	t.Helper()
	_, err := w.queue.Enqueue(t.Context(), storequeue.EnqueueInput{
		Kind: service.WeatherHistoryUserJobKind, UserID: userID, Payload: map[string]any{"tick": tick}, DedupKey: dedup,
		Options: storequeue.EnqueueOptions{Queue: service.WeatherHistoryQueue},
	})
	require.NoError(t, err)
}

func (w *weatherWorkers) waitIdle(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		var pending, failed int
		require.NoError(t, w.owner.QueryRow(t.Context(), `SELECT
			count(*) FILTER (WHERE state IN ('available', 'pending', 'running', 'scheduled', 'retryable')),
			count(*) FILTER (WHERE state IN ('cancelled', 'discarded'))
			FROM river_job WHERE queue = $1`, service.WeatherHistoryQueue).Scan(&pending, &failed))
		require.Zero(t, failed, "no weather job fails")
		return pending == 0
	}, 90*time.Second, 50*time.Millisecond)
}

func (w *weatherWorkers) jobCount(t *testing.T, kind string) int {
	t.Helper()
	var n int
	require.NoError(t, w.owner.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE args->>'kind' = $1`, kind).Scan(&n))
	return n
}

func (w *weatherWorkers) argsMatching(t *testing.T, pattern string) int {
	t.Helper()
	var n int
	require.NoError(t, w.owner.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE queue = $1 AND args::text ~ $2`, service.WeatherHistoryQueue, pattern).Scan(&n))
	return n
}

func countDay(t *testing.T, owner *pgxpool.Pool, userID any, day string) int {
	t.Helper()
	var n int
	require.NoError(t, owner.QueryRow(t.Context(), `SELECT count(*) FROM day_weather WHERE user_id = $1 AND day = $2`, userID, day).Scan(&n))
	return n
}
