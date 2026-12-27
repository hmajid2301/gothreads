package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationInsightsYearWeather(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	today := date(2026, 12, 20)
	owner, other := yearWeatherUser(t, pool), yearWeatherUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: other, IsAuthenticated: true})
	items := service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool)})
	wears := store.NewWearStore(pool)
	weather := store.NewDayWeatherStore(pool)
	settings := store.NewSettingsStore(db.New(pool))
	require.NoError(t, settings.SetUnits(ctx, owner, service.UnitsImperial))

	coat, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Navy Peacoat", Category: "Outerwear"})
	require.NoError(t, err)
	worn := []time.Time{date(2026, 1, 12), date(2026, 3, 1), date(2026, 7, 4), date(2026, 9, 9), today}
	for _, d := range append(worn, worn[0]) {
		_, err := wears.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: coat.ID, WornOn: d, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
	for _, w := range []service.RecordedWeather{
		storedWeather(owner, date(2026, 1, 12), -4, 2, 0, service.WeatherHomeAssumed),
		storedWeather(owner, date(2026, 3, 1), 3, 9, 4.1, service.WeatherHomeAssumed),
		storedWeather(owner, date(2026, 7, 4), 14, 24, 1, service.WeatherTrip),
		storedWeather(owner, date(2026, 5, 5), -20, 30, 50, service.WeatherHomeDaily),
	} {
		require.NoError(t, weather.InsertDayWeather(ctx, w))
	}
	require.NoError(t, weather.InsertDayWeather(otherCtx, storedWeather(other, date(2026, 9, 9), -30, -10, 20, service.WeatherHomeDaily)))

	outfits := mocks.NewMockInsightsOutfits(t)
	outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
	svc := service.NewInsightsService(service.NewInsightsServiceInput{
		Store: wears, Items: items, Archived: items, Outfits: outfits, Costs: items,
		History: service.NewRecordedWeatherService(weather), Settings: settings,
		Now: func() time.Time { return today.Add(12 * time.Hour) },
	})

	got, err := svc.Year(ctx, 2026)
	require.NoError(t, err)

	require.NoError(t, got.WeatherErr)
	require.NotNil(t, got.Weather)
	assert.Equal(t, 4, got.Weather.Logged, "today and the duplicate wear are not counted")
	assert.Equal(t, 3, got.Weather.Covered, "the other user's row and the unlogged day are ignored")
	assert.InDelta(t, 9.0, got.Weather.MedianHighC, 0.001)
	assert.Equal(t, date(2026, 1, 12), got.Weather.Coldest.Day)
	assert.Equal(t, 2, got.Weather.Wet)
	assert.True(t, got.Weather.Assumed)
	assert.Equal(t, service.UnitsImperial, got.Weather.Units)
}

func yearWeatherUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, 'Owner', $2, 'test')`, id, id.String())
	require.NoError(t, err)
	return id
}

func storedWeather(owner uuid.UUID, day time.Time, low, high, rain float64, basis service.WeatherLocationBasis) service.RecordedWeather {
	return service.RecordedWeather{
		UserID: owner, Day: day, TempMinC: low, TempMaxC: high, PrecipitationMM: rain, WeatherCode: 3,
		Latitude: 51.51, Longitude: -0.13, Timezone: "Europe/London", LocationName: "London", LocationBasis: basis, Source: service.WeatherArchive,
	}
}
