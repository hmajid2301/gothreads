package store_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationColdSnapHistory(t *testing.T) {
	pool, queries := gothreadstest.NewDBWithQueryLog(t)
	a, b := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), a), authContext(t.Context(), b)
	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	coldDay, mildDay := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	weather := store.NewDayWeatherStore(pool)
	wears := store.NewWearStore(pool)
	fixtures := coldFixtures{t: t, pool: pool}

	coat := fixtures.insertItem(ctxA, coldItem{owner: a, name: "Navy Peacoat", category: "Outerwear", outerwear: "Coat"})
	jumper := fixtures.insertItem(ctxA, coldItem{owner: a, name: "Aran Jumper", category: "Knitwear"})
	otherCoat := fixtures.insertItem(ctxB, coldItem{owner: b, name: "Grey Duffle", category: "Outerwear", outerwear: "Coat"})
	work := createOutfitWith(t, ctxA, db.New(pool), a, "Work", coat)
	evening := createOutfitWith(t, ctxA, db.New(pool), a, "Evening", coat, jumper)
	plannedDay := coldDay.AddDate(0, 0, 1)
	for _, entry := range []service.SetOutfitDayParams{
		{Day: coldDay, OutfitID: work.ID, Status: service.OutfitDayWorn},
		{Day: coldDay, OutfitID: evening.ID, Status: service.OutfitDayWorn, Append: true},
		{Day: plannedDay, OutfitID: work.ID, Status: service.OutfitDayPlanned},
	} {
		_, err := wears.SetOutfitDay(ctxA, entry)
		require.NoError(t, err)
	}
	_, err := pool.Exec(ctxA, `UPDATE items SET archived_at = now(), left_on = $2 WHERE id = $1`, jumper, today)
	require.NoError(t, err)
	for _, w := range []coldWear{
		{owner: a, item: jumper, on: mildDay},
		{owner: a, item: coat, on: today},
		{owner: a, item: coat, on: coldDay.AddDate(0, 0, -1)},
	} {
		fixtures.insertWear(ctxA, w)
	}
	fixtures.insertWear(ctxB, coldWear{owner: b, item: otherCoat, on: mildDay})
	for _, w := range []coldWeatherFixture{
		{owner: a, day: coldDay, low: -3, basis: service.WeatherHomeAssumed},
		{owner: a, day: mildDay, low: -2.9, basis: service.WeatherHomeDaily},
		{owner: a, day: today, low: -9, basis: service.WeatherHomeDaily},
		{owner: a, day: coldDay.AddDate(0, 0, -1), low: -10, basis: service.WeatherTrip},
		{owner: a, day: plannedDay, low: -10, basis: service.WeatherTrip},
	} {
		require.NoError(t, weather.InsertDayWeather(ctxA, coldRow(w)))
	}
	require.NoError(t, weather.InsertDayWeather(ctxB, coldRow(coldWeatherFixture{owner: b, day: mildDay, low: -10, basis: service.WeatherHomeDaily})))

	forecast := mocks.NewMockInsightsWeather(t)
	forecast.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{
		"2026-12-26": {TempMin: -2}, "2026-12-27": {TempMin: -3},
	}, nil)
	items := service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool), Transactions: store.NewItemTransactions(pool)})
	insights := service.NewInsightsService(service.NewInsightsServiceInput{
		Store: wears, Calendar: wears, States: service.NewInsightStateService(store.NewInsightStateStore(pool)),
		Items: items, Archived: items,
		Weather: forecast, History: service.NewRecordedWeatherWithColdWear(weather), Logger: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return today.Add(10 * time.Hour) },
	})

	queries.Reset()
	inbox, err := insights.Inbox(ctxA)
	require.NoError(t, err)
	assert.Equal(t, []string{"LatestColdWear"}, coldHistoryQueries(queries.Names()))

	queries.Reset()
	card, err := insights.Card(ctxA, "cold_snap:2026-12-26")
	require.NoError(t, err)
	assert.Equal(t, []string{"LatestColdWear"}, coldHistoryQueries(queries.Names()))

	var fromInbox *service.ColdHistory
	for _, c := range inbox.Cards {
		if c.Rule == service.RuleColdSnap {
			fromInbox = c.LastCold
		}
	}
	require.NotNil(t, card.LastCold)
	assert.Equal(t, card.LastCold, fromInbox)
	assert.Equal(t, coldDay, card.LastCold.Day)
	assert.True(t, card.LastCold.Assumed())
	assert.Equal(t, "Last time it was this cold, you wore Navy Peacoat and Aran Jumper.", card.LastCold.Summary())
	assert.Equal(t, "25 Nov 2026 · daily low −3°C", card.LastCold.DayLine())

	for _, tt := range []struct {
		name string
		ctx  context.Context
	}{
		{name: "different owner", ctx: ctxB},
		{name: "no identity", ctx: t.Context()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			match, err := weather.LatestColdWear(tt.ctx, service.ColdWearInput{UserID: a, Today: today, TargetLowC: -3})

			require.NoError(t, err)
			assert.Nil(t, match)
		})
	}
}

func coldHistoryQueries(names []string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return name != "LatestColdWear" && name != "ListDayWeatherByDays" })
}

type coldFixtures struct {
	t    *testing.T
	pool *pgxpool.Pool
}

type coldItem struct {
	owner     uuid.UUID
	name      string
	category  string
	outerwear string
}

func (f coldFixtures) insertItem(ctx context.Context, in coldItem) uuid.UUID {
	f.t.Helper()

	var id uuid.UUID
	require.NoError(f.t, f.pool.QueryRow(ctx,
		`INSERT INTO items (user_id, name, category, outerwear_type) VALUES ($1, $2, $3, NULLIF($4, '')) RETURNING id`,
		in.owner, in.name, in.category, in.outerwear,
	).Scan(&id))
	return id
}

type coldWear struct {
	owner uuid.UUID
	item  uuid.UUID
	on    time.Time
}

func (f coldFixtures) insertWear(ctx context.Context, in coldWear) {
	f.t.Helper()

	_, err := f.pool.Exec(ctx, `INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, $3, 'manual')`, in.owner, in.item, in.on)
	require.NoError(f.t, err)
}

type coldWeatherFixture struct {
	owner uuid.UUID
	day   time.Time
	low   float64
	basis service.WeatherLocationBasis
}

func coldRow(in coldWeatherFixture) service.RecordedWeather {
	return service.RecordedWeather{
		UserID: in.owner, Day: in.day, TempMinC: in.low, TempMaxC: in.low + 6, WeatherCode: 3, Latitude: 51.5, Longitude: -0.1,
		Timezone: "Europe/London", LocationName: "Home", LocationBasis: in.basis, Source: service.WeatherArchive,
	}
}
