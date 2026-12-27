package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationWearService_ItemHistoryWeather(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	items := gothreadstest.NewItemService(pool)
	wearStore := store.NewWearStore(pool)
	weather := store.NewDayWeatherStore(pool)
	settings := store.NewSettingsStore(db.New(pool))
	wears := service.NewWearService(wearStore).
		WithItems(items).
		WithRepairs(store.NewRepairStore(pool)).
		WithWeather(service.NewRecordedWeatherService(weather), settings)
	a, b := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), a), authContext(t.Context(), b)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	row := func(user uuid.UUID, on time.Time, minC, maxC float64, basis service.WeatherLocationBasis) service.RecordedWeather {
		return service.RecordedWeather{UserID: user, Day: on, TempMinC: minC, TempMaxC: maxC, PrecipitationMM: 4.1,
			WeatherCode: 61, Latitude: 53.8, Longitude: -1.55, Timezone: "Europe/London", LocationName: "Leeds",
			LocationBasis: basis, Source: service.WeatherArchive}
	}

	coat, err := items.CreateItem(ctxA, a, service.CreateItemInput{Name: "Navy Peacoat", Category: "Outerwear"})
	require.NoError(t, err)
	wornOn := []time.Time{day(4), day(10), day(10), day(18), day(20)}
	for _, on := range wornOn {
		_, err := wearStore.CreateWearEvent(ctxA, service.CreateWearEventInput{ItemID: coat.ID, WornOn: on, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
	require.NoError(t, weather.InsertDayWeather(ctxA, row(a, day(4), 5, 12, service.WeatherHomeAssumed)))
	require.NoError(t, weather.InsertDayWeather(ctxA, row(a, day(10), -4, 3, service.WeatherHomeDaily)))
	require.NoError(t, weather.InsertDayWeather(ctxA, row(a, day(18), 2, 9, service.WeatherTrip)))
	require.NoError(t, weather.InsertDayWeather(ctxB, row(b, day(20), -20, 30, service.WeatherHomeDaily)))
	require.NoError(t, settings.SetUnits(ctxA, a, service.UnitsImperial))

	got, err := wears.ItemHistory(ctxA, coat.ID)
	require.NoError(t, err)

	assert.Equal(t, service.UnitsImperial, got.Units)
	assert.Equal(t, &service.CoatThermometer{MinC: -4, MaxC: 12, Days: 3}, got.Coat)
	highs := map[string]float64{}
	for _, w := range got.Wears {
		if w.Weather != nil {
			highs[w.WornOn.Format(time.DateOnly)] = w.Weather.TempMaxC
			assert.Equal(t, a, w.Weather.UserID)
		}
	}
	assert.Equal(t, map[string]float64{"2026-12-04": 12, "2026-12-10": 3, "2026-12-18": 9}, highs)

	for _, w := range got.Wears {
		if w.WornOn.Equal(day(18)) {
			_, err := wears.DeleteWear(ctxA, service.DeleteWearEventInput{ItemID: coat.ID, WearID: w.ID})
			require.NoError(t, err)
		}
	}

	got, err = wears.ItemHistory(ctxA, coat.ID)
	require.NoError(t, err)

	assert.Nil(t, got.Coat)
	assert.Len(t, got.Wears, len(wornOn)-1)
	left, err := weather.ListDayWeatherByDays(ctxA, service.WeatherDaysInput{UserID: a, Days: []time.Time{day(18)}})
	require.NoError(t, err)
	assert.Len(t, left, 1)
}
