package store_test

import (
	"context"
	"log/slog"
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
	pool := gothreadstest.NewDB(t)
	a, b := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), a), authContext(t.Context(), b)
	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	coldDay, mildDay := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	weather := store.NewDayWeatherStore(pool)

	coat := insertColdItem(t, ctxA, pool, coldItem{owner: a, name: "Navy Peacoat", category: "Outerwear", outerwear: "Coat"})
	jumper := insertColdItem(t, ctxA, pool, coldItem{owner: a, name: "Aran Jumper", category: "Knitwear"})
	otherCoat := insertColdItem(t, ctxB, pool, coldItem{owner: b, name: "Grey Duffle", category: "Outerwear", outerwear: "Coat"})
	insertColdWear(t, ctxA, pool, a, coat, coldDay)
	insertColdWear(t, ctxA, pool, a, jumper, mildDay)
	insertColdWear(t, ctxB, pool, b, otherCoat, mildDay)
	require.NoError(t, weather.InsertDayWeather(ctxA, coldRow(a, coldDay, -3, service.WeatherHomeAssumed)))
	require.NoError(t, weather.InsertDayWeather(ctxA, coldRow(a, mildDay, 4, service.WeatherHomeDaily)))
	require.NoError(t, weather.InsertDayWeather(ctxB, coldRow(b, mildDay, -10, service.WeatherHomeDaily)))

	forecast := mocks.NewMockInsightsWeather(t)
	forecast.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{"2026-12-27": {TempMin: -2}}, nil)
	wears := store.NewWearStore(pool)
	insights := service.NewInsightsService(service.NewInsightsServiceInput{
		Store: wears, Calendar: wears, States: service.NewInsightStateService(store.NewInsightStateStore(pool)),
		Items:   service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool), Transactions: store.NewItemTransactions(pool)}),
		Weather: forecast, History: service.NewRecordedWeatherService(weather), Logger: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return today.Add(10 * time.Hour) },
	})

	inbox, err := insights.Inbox(ctxA)
	require.NoError(t, err)
	card, err := insights.Card(ctxA, "cold_snap:2026-12-27")
	require.NoError(t, err)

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
	assert.Equal(t, "Last time it was this cold, you wore the Navy Peacoat.", card.LastCold.Summary())
	assert.Equal(t, "25 Nov 2026 · daily low −3°C", card.LastCold.DayLine())
}

type coldItem struct {
	owner     uuid.UUID
	name      string
	category  string
	outerwear string
}

func insertColdItem(t *testing.T, ctx context.Context, pool *pgxpool.Pool, in coldItem) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO items (user_id, name, category, outerwear_type) VALUES ($1, $2, $3, NULLIF($4, '')) RETURNING id`,
		in.owner, in.name, in.category, in.outerwear,
	).Scan(&id))
	return id
}

func insertColdWear(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, item uuid.UUID, on time.Time) {
	t.Helper()

	_, err := pool.Exec(ctx, `INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, $3, 'manual')`, owner, item, on)
	require.NoError(t, err)
}

func coldRow(owner uuid.UUID, day time.Time, low float64, basis service.WeatherLocationBasis) service.RecordedWeather {
	return service.RecordedWeather{
		UserID: owner, Day: day, TempMinC: low, TempMaxC: low + 6, WeatherCode: 3, Latitude: 51.5, Longitude: -0.1,
		Timezone: "Europe/London", LocationName: "Home", LocationBasis: basis, Source: service.WeatherArchive,
	}
}
