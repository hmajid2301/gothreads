package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/weather"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationWeatherHistoryStore_MissingDays(t *testing.T) {
	t.Parallel()

	env := setupWeatherHistory(t)
	other := createUser(t, env.pool)
	env.wear(t, env.userID, "2025-01-03")
	env.wear(t, other, "2025-02-02")
	env.calendar(t, "2025-01-03", "worn")
	env.calendar(t, "2025-06-10", "planned")
	env.calendar(t, "2026-12-01", "worn")
	env.calendar(t, "2026-12-01", "worn")
	env.calendar(t, "2027-01-05", "planned")
	env.exec(t, `INSERT INTO day_weather (user_id, day, temp_min_c, temp_max_c, precipitation_mm, weather_code, latitude, longitude, timezone, location_name, location_basis, source)
		VALUES ($1, '2025-06-10', 1, 2, 0, 3, 51.5, -0.12, 'Europe/London', 'London', 'home_assumed', 'open_meteo_archive')`, env.userID)
	all := service.WeatherWindow{From: service.WeatherHistoryFloor, Through: wday("2026-12-26")}

	days, err := env.store.MissingWeatherDays(env.ctx, all)
	require.NoError(t, err)
	assert.Equal(t, []time.Time{wday("2025-01-03"), wday("2026-12-01")}, days)

	recorded, err := env.store.RecordedWeatherDays(env.ctx, all)
	require.NoError(t, err)
	assert.Equal(t, []time.Time{wday("2025-06-10")}, recorded)

	first, err := env.store.MissingWeatherBuckets(env.ctx, service.WeatherBucketScan{From: all.From, Through: all.Through, PageSize: 1})
	require.NoError(t, err)
	require.Equal(t, []time.Time{service.WeatherBucketStart(wday("2025-01-03"))}, first)
	next, err := env.store.MissingWeatherBuckets(env.ctx, service.WeatherBucketScan{From: service.WeatherBucketEnd(first[0]).AddDate(0, 0, 1), Through: all.Through, PageSize: 16})
	require.NoError(t, err)
	assert.Equal(t, []time.Time{service.WeatherBucketStart(wday("2026-12-01"))}, next)

	anonymous, err := env.store.MissingWeatherDays(t.Context(), all)
	require.NoError(t, err)
	assert.Empty(t, anonymous)
}

func TestIntegrationWeatherHistoryStore_SharedBudget(t *testing.T) {
	t.Parallel()

	env := setupWeatherHistory(t)
	budget := service.WeatherReservation{Interval: 5 * time.Second, DailyLimit: 100, Horizon: 10 * time.Minute}
	reserve := func(jobID int64) service.WeatherSlot {
		t.Helper()
		in := budget
		in.JobID = jobID
		slot, err := env.store.ReserveWeatherSlot(t.Context(), in)
		require.NoError(t, err)
		return slot
	}

	var wg sync.WaitGroup
	slots := make([]service.WeatherSlot, 4)
	for i := range slots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := budget
			in.JobID = int64(i + 1)
			slot, err := env.store.ReserveWeatherSlot(t.Context(), in)
			assert.NoError(t, err)
			slots[i] = slot
		}()
	}
	wg.Wait()
	var granted int
	var held []time.Time
	for _, slot := range slots {
		if slot.Granted {
			granted++
			continue
		}
		require.True(t, slot.Held, "waiting workers hold a slot")
		held = append(held, slot.At)
	}
	assert.Equal(t, 1, granted, "workers share one slot at a time")
	slices.SortFunc(held, time.Time.Compare)
	require.Len(t, held, 3)
	assert.Equal(t, 5*time.Second, held[1].Sub(held[0]), "every waiting worker gets its own future slot")
	assert.Equal(t, 5*time.Second, held[2].Sub(held[1]))

	waiting := slices.IndexFunc(slots, func(s service.WeatherSlot) bool { return s.Held && s.At.Equal(held[0]) }) + 1
	assert.Equal(t, service.WeatherSlot{At: held[0], Held: true}, reserve(int64(waiting)), "waking early keeps the same slot")
	env.exec(t, `UPDATE weather_history_slots SET slot_at = now() - interval '1 second' WHERE job_id = $1`, waiting)
	assert.True(t, reserve(int64(waiting)).Granted, "the held slot is used once it is due")
	assert.Equal(t, 2, countAll(t, env.owner, "weather_history_slots"))

	before := budgetRow(t, env)
	unheld := reserve(0)
	assert.False(t, unheld.Granted)
	assert.False(t, unheld.Held, "work outside a job never holds a slot")
	assert.Equal(t, before, budgetRow(t, env), "a slot that is not held is not taken")

	env.exec(t, `DELETE FROM weather_history_slots`)
	env.exec(t, `UPDATE weather_history_budget SET next_slot_at = 'epoch', budget_day = (now() AT TIME ZONE 'UTC')::date, used_today = 100`)
	budget.Horizon = 48 * time.Hour
	first, second := reserve(10), reserve(11)
	tomorrow := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	assert.Equal(t, service.WeatherSlot{At: tomorrow, Held: true}, first, "the daily limit waits for the next UTC day")
	assert.Equal(t, tomorrow.Add(5*time.Second), second.At, "no thundering herd at midnight")

	env.exec(t, `DELETE FROM weather_history_slots`)
	env.exec(t, `UPDATE weather_history_budget SET next_slot_at = 'epoch', used_today = 0, budget_day = 'epoch'`)
	until := time.Now().Add(15 * time.Minute).UTC().Truncate(time.Microsecond)
	extended, err := env.store.CooldownWeather(t.Context(), until)
	require.NoError(t, err)
	assert.True(t, extended)
	extended, err = env.store.CooldownWeather(t.Context(), until.Add(-14*time.Minute))
	require.NoError(t, err)
	assert.False(t, extended, "cooldown never shortens")
	assert.Equal(t, service.WeatherSlot{At: until, Held: true}, reserve(20), "a cooldown pushes every slot past it")

	env.exec(t, `UPDATE weather_history_slots SET slot_at = now() - interval '1 second' WHERE job_id = 20`)
	assert.Equal(t, service.WeatherSlot{At: until.Add(5 * time.Second), Held: true}, reserve(20), "a held slot inside a new cooldown is moved after it")
}

func TestIntegrationWeatherHistoryStore_ArchiveAttempts(t *testing.T) {
	t.Parallel()

	env := setupWeatherHistory(t)
	other := createUser(t, env.pool)
	attempt := service.WeatherArchiveAttempt{BucketStart: wday("2025-01-01"), Selector: "abc"}
	window := service.WeatherWindow{From: wday("2024-12-01"), Through: wday("2025-02-01")}

	require.NoError(t, env.store.RecordArchiveAttempt(env.ctx, attempt))
	require.NoError(t, env.store.RecordArchiveAttempt(env.ctx, attempt))

	got, err := env.store.RecentArchiveAttempts(env.ctx, window)
	require.NoError(t, err)
	assert.Equal(t, []service.WeatherArchiveAttempt{attempt}, got)
	others, err := env.store.RecentArchiveAttempts(authContext(t.Context(), other), window)
	require.NoError(t, err)
	assert.Empty(t, others, "attempts are private to their owner")

	env.exec(t, `UPDATE weather_history_archive_attempts SET attempted_at = now() - interval '6 days 23 hours'`)
	got, err = env.store.RecentArchiveAttempts(env.ctx, window)
	require.NoError(t, err)
	assert.Len(t, got, 1, "still inside the rolling seven days")

	env.exec(t, `UPDATE weather_history_archive_attempts SET attempted_at = now() - interval '7 days 1 minute'`)
	got, err = env.store.RecentArchiveAttempts(env.ctx, window)
	require.NoError(t, err)
	assert.Empty(t, got, "a week later the bucket may be tried again")

	require.NoError(t, env.store.RecordArchiveAttempt(env.ctx, service.WeatherArchiveAttempt{BucketStart: wday("2025-01-15"), Selector: "abc"}))
	assert.Equal(t, 1, countRows(t, env.owner, "weather_history_archive_attempts", env.userID), "old attempts are pruned")

	var forced bool
	require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT relforcerowsecurity FROM pg_class WHERE relname = 'weather_history_archive_attempts'`).Scan(&forced))
	assert.True(t, forced)
	_, err = env.pool.Exec(t.Context(), `DELETE FROM users WHERE id = $1`, env.userID)
	require.NoError(t, err)
	assert.Zero(t, countRows(t, env.owner, "weather_history_archive_attempts", env.userID), "account deletion cascades")
}

func TestIntegrationWeatherHistoryStore_SaveGuards(t *testing.T) {
	t.Parallel()

	env := setupWeatherHistory(t)
	daily := wday("2026-12-26")
	window := service.WeatherWindow{From: wday("2026-12-20"), Through: daily}
	home, err := env.store.WeatherHome(env.ctx)
	require.NoError(t, err)
	require.True(t, home.Valid())
	london := func(day string, basis service.WeatherLocationBasis) service.RecordedWeather {
		return service.RecordedWeather{
			UserID: env.userID, Day: wday(day), TempMinC: 2, TempMaxC: 9, PrecipitationMM: 4.1, WeatherCode: 61,
			Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London", LocationName: "London", LocationBasis: basis, Source: service.WeatherPastForecast,
		}
	}
	saveResult := func(generation uuid.UUID, rows ...service.RecordedWeather) service.WeatherSaveResult {
		t.Helper()
		res, err := env.store.SaveWeather(env.ctx, service.WeatherSave{Generation: generation, DailyDay: daily, Window: window, Rows: rows})
		require.NoError(t, err)
		return res
	}
	save := func(generation uuid.UUID, rows ...service.RecordedWeather) int {
		t.Helper()
		return saveResult(generation, rows...).Inserted
	}

	assert.Equal(t, 2, save(home.Generation, london("2026-12-26", service.WeatherHomeDaily), london("2026-12-25", service.WeatherHomeAssumed)))
	retry := london("2026-12-26", service.WeatherHomeDaily)
	retry.TempMaxC = 20
	assert.Equal(t, service.WeatherSaveResult{AlreadyRecorded: 1}, saveResult(home.Generation, retry), "retries never revise a recorded day")
	assert.Equal(t, service.WeatherSaveResult{Stale: 1}, saveResult(home.Generation, london("2026-12-24", service.WeatherHomeDaily)), "basis must match the resolved day")
	assert.Equal(t, service.WeatherSaveResult{Stale: 1}, saveResult(uuid.Must(uuid.NewV4()), london("2026-12-24", service.WeatherHomeAssumed)), "old generation is rejected")

	env.exec(t, `INSERT INTO trips (user_id, destination, depart_on, return_on, bag, latitude, longitude) VALUES ($1, 'Paris', '2026-12-22', '2026-12-23', 'carry_on', 48.85, 2.35)`, env.userID)
	assert.Equal(t, 0, save(home.Generation, london("2026-12-23", service.WeatherHomeAssumed)), "trip added after the request")
	rome := london("2026-12-22", service.WeatherTrip)
	rome.Latitude, rome.Longitude, rome.LocationName = 41.9, 12.5, "Paris"
	assert.Equal(t, 0, save(home.Generation, rome), "trip coordinates changed after the request")
	paris := rome
	paris.Latitude, paris.Longitude = 48.85, 2.35
	assert.Equal(t, 1, save(home.Generation, paris))

	settings := store.NewSettingsStore(db.New(env.pool))
	require.NoError(t, settings.SetLocation(env.ctx, env.userID, &service.Location{Name: "Manchester", Latitude: 53.48, Longitude: -2.24, Timezone: "Europe/London"}))
	moved, err := env.store.WeatherHome(env.ctx)
	require.NoError(t, err)
	assert.Equal(t, home.Generation, moved.Generation, "settings updates keep the generation")
	assert.Equal(t, 0, save(home.Generation, london("2026-12-21", service.WeatherHomeAssumed)), "home moved after the request")

	require.NoError(t, settings.SetLocation(env.ctx, env.userID, nil))
	assert.Equal(t, 0, save(home.Generation, london("2026-12-21", service.WeatherHomeAssumed)), "cleared home")
	assert.Equal(t, 3, countRows(t, env.owner, "day_weather", env.userID), "clearing the home keeps snapshots")
	stored, err := service.NewRecordedWeatherService(store.NewDayWeatherStore(env.pool)).ByDays(env.ctx, service.WeatherDaysInput{UserID: env.userID, Days: []time.Time{wday("2026-12-26")}})
	require.NoError(t, err)
	assert.InDelta(t, 9.0, stored[wday("2026-12-26")].TempMaxC, 0)
	assert.Equal(t, "London", stored[wday("2026-12-26")].LocationName, "home changes never reassign a day")

	require.NoError(t, settings.SetLocation(env.ctx, env.userID, &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London"}))
	env.exec(t, `INSERT INTO imports (id, user_id, status, zip_key) VALUES ($1, $2, 'running', 'imports/x.zip')`, uuid.Must(uuid.NewV7()), env.userID)
	assert.Equal(t, 0, save(home.Generation, london("2026-12-21", service.WeatherHomeAssumed)), "import running")
	env.exec(t, `UPDATE imports SET status = 'done' WHERE user_id = $1`, env.userID)

	var wg sync.WaitGroup
	var total atomic.Int32
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := env.store.SaveWeather(env.ctx, service.WeatherSave{Generation: home.Generation, DailyDay: daily, Window: window, Rows: []service.RecordedWeather{london("2026-12-20", service.WeatherHomeAssumed)}})
			assert.NoError(t, err)
			total.Add(int32(res.Inserted))
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, total.Load(), "two workers racing for one day insert once")
}

func TestIntegrationWeatherHistory_ImportReplacesWeather(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	ctx := authContext(t.Context(), userID)
	weatherStore := store.NewWeatherHistoryStore(env.pool)
	_, err := env.owner.Exec(t.Context(), `INSERT INTO day_weather (user_id, day, temp_min_c, temp_max_c, precipitation_mm, weather_code, latitude, longitude, timezone, location_name, location_basis, source)
		VALUES ($1, '2026-12-01', 12, 19, 0, 1, -36.85, 174.76, 'Pacific/Auckland', 'Auckland', 'home_assumed', 'open_meteo_archive')`, userID)
	require.NoError(t, err)
	require.NoError(t, weatherStore.RecordArchiveAttempt(ctx, service.WeatherArchiveAttempt{BucketStart: wday("2026-11-30"), Selector: "abc"}))
	before, err := weatherStore.WeatherHome(ctx)
	require.NoError(t, err)
	export, err := env.exports.Export(ctx)
	require.NoError(t, err)

	raw, err := json.Marshal(export)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "precipitation", "weather is not exported")

	broken := roundTripExport(t, export)
	broken.Trips[0].Destination = "bad\x00name"
	require.Error(t, env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: broken}))
	assert.Equal(t, 1, countRows(t, env.owner, "day_weather", userID), "failed import keeps weather")
	unchanged, err := weatherStore.WeatherHome(ctx)
	require.NoError(t, err)
	assert.Equal(t, before.Generation, unchanged.Generation)

	require.NoError(t, env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)}))
	assert.Zero(t, countRows(t, env.owner, "day_weather", userID), "successful import wipes weather")
	assert.Zero(t, countRows(t, env.owner, "weather_history_archive_attempts", userID), "and its archive attempts")
	after, err := weatherStore.WeatherHome(ctx)
	require.NoError(t, err)
	assert.NotEqual(t, before.Generation, after.Generation, "replacement starts a new generation")
	assert.Equal(t, before.Name, after.Name)

	row := service.RecordedWeather{
		UserID: userID, Day: wday("2026-12-01"), TempMinC: 1, TempMaxC: 2, PrecipitationMM: 0, WeatherCode: 1,
		Latitude: *after.Latitude, Longitude: *after.Longitude, Timezone: "Pacific/Auckland", LocationName: after.Name, LocationBasis: service.WeatherHomeAssumed, Source: service.WeatherArchive,
	}
	window := service.WeatherWindow{From: wday("2026-12-01"), Through: wday("2026-12-01")}
	res, err := weatherStore.SaveWeather(ctx, service.WeatherSave{Generation: before.Generation, DailyDay: wday("2026-12-26"), Window: window, Rows: []service.RecordedWeather{row}})
	require.NoError(t, err)
	assert.Equal(t, service.WeatherSaveResult{Stale: 1}, res, "a worker that read before the restore is rejected")

	missing, err := weatherStore.MissingWeatherDays(ctx, service.WeatherWindow{From: service.WeatherHistoryFloor, Through: wday("2026-12-26")})
	require.NoError(t, err)
	assert.Equal(t, []time.Time{wday("2026-12-01")}, missing, "next sweep rediscovers restored dates")
	res, err = weatherStore.SaveWeather(ctx, service.WeatherSave{Generation: after.Generation, DailyDay: wday("2026-12-26"), Window: window, Rows: []service.RecordedWeather{row}})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Inserted)
}

func TestIntegrationWeatherHistoryService_Backfill(t *testing.T) {
	t.Parallel()

	env := setupWeatherHistory(t)
	for _, day := range []string{"2025-01-03", "2025-01-10", "2025-06-10", "2026-12-25"} {
		env.wear(t, env.userID, day)
	}
	env.calendar(t, "2025-01-06", "planned")
	env.exec(t, `INSERT INTO trips (user_id, destination, depart_on, return_on, bag, latitude, longitude) VALUES ($1, 'Paris', '2025-06-09', '2025-06-11', 'carry_on', 48.85, 2.35)`, env.userID)
	provider := newFakeOpenMeteo(t, "2025-01-06")
	start := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	svc := newRealWeatherHistoryService(env.store, provider.url, start.Add(time.Minute))

	env.runWeatherHistory(t, svc, start)

	rows := env.weatherRows(t)
	assert.Equal(t, map[string]string{
		"2025-01-03": "home_assumed/open_meteo_archive/London/Europe/London",
		"2025-01-10": "home_assumed/open_meteo_archive/London/Europe/London",
		"2025-06-10": "trip/open_meteo_archive/Paris/Europe/Paris",
		"2026-12-24": "home_assumed/open_meteo_past_forecast/London/Europe/London",
		"2026-12-25": "home_assumed/open_meteo_past_forecast/London/Europe/London",
		"2026-12-26": "home_daily/open_meteo_past_forecast/London/Europe/London",
	}, rows, "the null day stays blank")
	assert.Equal(t, []string{
		"forecast:51.5,-0.12:2026-12-24..2026-12-26",
		"archive:51.5,-0.12:2025-01-03..2025-01-03",
		"archive:51.5,-0.12:2025-01-06..2025-01-10",
		"archive:48.85,2.35:2025-06-10..2025-06-10",
	}, provider.requests())

	env.runWeatherHistory(t, svc, start.Add(time.Hour))

	assert.Len(t, provider.requests(), 4, "a replay the same week asks for nothing")

	env.exec(t, `UPDATE weather_history_archive_attempts SET attempted_at = now() - interval '7 days 1 minute'`)
	env.runWeatherHistory(t, svc, start.Add(2*time.Hour))

	assert.Equal(t, "archive:51.5,-0.12:2025-01-06..2025-01-06", provider.requests()[4], "a week later the replay re-asks only the hole")
	assert.Len(t, provider.requests(), 5)
	assert.Equal(t, rows, env.weatherRows(t))
}

type weatherHistoryEnv struct {
	pool   *pgxpool.Pool
	owner  *pgxpool.Pool
	store  *store.WeatherHistoryStore
	userID uuid.UUID
	ctx    context.Context
	itemID uuid.UUID
	outfit uuid.UUID
}

func setupWeatherHistory(t *testing.T) weatherHistoryEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	env := weatherHistoryEnv{pool: pool, owner: gothreadstest.OwnerPool(t, pool), store: store.NewWeatherHistoryStore(pool), userID: createUser(t, pool)}
	env.ctx = authContext(t.Context(), env.userID)
	env.exec(t, `INSERT INTO user_settings (user_id, location_name, latitude, longitude, location_timezone) VALUES ($1, 'London', 51.5, -0.12, 'Europe/London')`, env.userID)
	items := gothreadstest.NewItemService(pool)
	env.itemID = createItem(t, env.ctx, items, env.userID).ID
	outfit, err := newOutfitService(pool).CreateOutfit(env.ctx, env.userID, service.CreateOutfitInput{Name: "Weekday", ItemIDs: []uuid.UUID{env.itemID}})
	require.NoError(t, err)
	env.outfit = outfit.ID
	return env
}

func (e weatherHistoryEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := e.owner.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

func (e weatherHistoryEnv) wear(t *testing.T, userID uuid.UUID, day string) {
	t.Helper()
	itemID := e.itemID
	if userID != e.userID {
		require.NoError(t, e.owner.QueryRow(t.Context(), `INSERT INTO items (user_id, name, category) VALUES ($1, 'Oxford shirt', 'Tops') RETURNING id`, userID).Scan(&itemID))
	}
	e.exec(t, `INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, $3, 'manual')`, userID, itemID, day)
}

func (e weatherHistoryEnv) calendar(t *testing.T, day, status string) {
	t.Helper()
	e.exec(t, `INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, $4)`, e.userID, day, e.outfit, status)
}

func (e weatherHistoryEnv) runWeatherHistory(t *testing.T, svc *service.WeatherHistoryService, tick time.Time) {
	t.Helper()
	plan, err := svc.Plan(e.ctx, service.WeatherPlanInput{Tick: tick})
	require.NoError(t, err)
	require.False(t, plan.Skipped)
	require.True(t, plan.Next.IsZero())
	for _, g := range plan.Groups {
		in := service.WeatherFetchInput{DailyDay: plan.DailyDay, Daily: g.Daily, Window: service.WeatherWindow{From: g.From, Through: g.Through}, Source: g.Source, Selector: g.Selector}
		require.Eventually(t, func() bool {
			_, err := svc.Fetch(e.ctx, in)
			if errors.As(err, new(*service.WeatherDeferError)) {
				return false
			}
			require.NoError(t, err)
			return true
		}, 10*time.Second, 5*time.Millisecond)
	}
}

func newRealWeatherHistoryService(historyStore service.WeatherHistoryStore, providerURL string, now time.Time) *service.WeatherHistoryService {
	return service.NewWeatherHistoryService(service.NewWeatherHistoryServiceInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: historyStore,
		Config:   service.WeatherHistoryConfig{Enabled: true, MinInterval: time.Millisecond, Secret: []byte("integration-secret")},
		Provider: weather.NewHistoryClient(weather.HistoryClientInput{ForecastURL: providerURL, ArchiveURL: providerURL}),
		Now:      func() time.Time { return now },
		Jitter:   func(time.Duration) time.Duration { return 0 },
	})
}

func budgetRow(t *testing.T, env weatherHistoryEnv) string {
	t.Helper()
	var row string
	require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT row(next_slot_at, cooldown_until, budget_day, used_today)::text FROM weather_history_budget`).Scan(&row))
	return row
}

func countAll(t *testing.T, owner *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	require.NoError(t, owner.QueryRow(t.Context(), fmt.Sprintf("SELECT count(*) FROM %s", table)).Scan(&n))
	return n
}

func (e weatherHistoryEnv) weatherRows(t *testing.T) map[string]string {
	t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT day::text, location_basis, source, location_name, timezone FROM day_weather ORDER BY day`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var day, basis, source, name, zone string
		require.NoError(t, rows.Scan(&day, &basis, &source, &name, &zone))
		out[day] = strings.Join([]string{basis, source, name, zone}, "/")
	}
	require.NoError(t, rows.Err())
	return out
}

type fakeOpenMeteo struct {
	url  string
	mu   sync.Mutex
	seen []string
}

func newFakeOpenMeteo(t *testing.T, nullDays ...string) *fakeOpenMeteo {
	t.Helper()
	f := &fakeOpenMeteo{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		kind := strings.TrimPrefix(r.URL.Path, "/v1/")
		f.mu.Lock()
		f.seen = append(f.seen, fmt.Sprintf("%s:%s,%s:%s..%s", kind, q.Get("latitude"), q.Get("longitude"), q.Get("start_date"), q.Get("end_date")))
		f.mu.Unlock()
		zone := map[string]string{"48.85": "Europe/Paris", "-36.85": "Pacific/Auckland"}[q.Get("latitude")]
		if zone == "" {
			zone = "Europe/London"
		}
		from, _ := time.Parse(time.DateOnly, q.Get("start_date"))
		through, _ := time.Parse(time.DateOnly, q.Get("end_date"))
		var times, mins, maxs, precip, codes []string
		for d := from; !d.After(through); d = d.AddDate(0, 0, 1) {
			times = append(times, fmt.Sprintf("%q", d.Format(time.DateOnly)))
			value := "3"
			for _, n := range nullDays {
				if n == d.Format(time.DateOnly) {
					value = "null"
				}
			}
			mins, maxs, precip, codes = append(mins, value), append(maxs, "9"), append(precip, "1.2"), append(codes, "61")
		}
		_, _ = fmt.Fprintf(w, `{"timezone":%q,"daily_units":{"time":"iso8601","temperature_2m_min":"°C","temperature_2m_max":"°C","precipitation_sum":"mm","weather_code":"wmo code"},"daily":{"time":[%s],"temperature_2m_min":[%s],"temperature_2m_max":[%s],"precipitation_sum":[%s],"weather_code":[%s]}}`,
			zone, strings.Join(times, ","), strings.Join(mins, ","), strings.Join(maxs, ","), strings.Join(precip, ","), strings.Join(codes, ","))
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fakeOpenMeteo) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.seen...)
}

func wday(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}
