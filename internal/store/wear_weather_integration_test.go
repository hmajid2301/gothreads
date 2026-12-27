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
	queries := db.New(pool)
	settings := store.NewSettingsStore(queries)
	wears := service.NewWearService(wearStore).
		WithItems(items).
		WithRepairs(store.NewRepairStore(pool)).
		WithWeather(service.NewRecordedWeatherService(weather), settings)
	a, b := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), a), authContext(t.Context(), b)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

	coat, err := items.CreateItem(ctxA, a, service.CreateItemInput{Name: "Navy Peacoat", Category: "Outerwear"})
	require.NoError(t, err)
	for _, on := range []time.Time{day(4), day(18), day(20)} {
		_, err := wearStore.CreateWearEvent(ctxA, service.CreateWearEventInput{ItemID: coat.ID, WornOn: on, Source: service.WearSourceManual})
		require.NoError(t, err)
	}

	sharedDay := day(10)
	work, err := queries.CreateOutfit(ctxA, db.CreateOutfitParams{UserID: a, Name: "Work", ItemIds: []uuid.UUID{coat.ID}, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
	workEntry, err := wearStore.SetOutfitDay(ctxA, service.SetOutfitDayParams{Day: sharedDay, OutfitID: work.ID, Status: service.OutfitDayWorn})
	require.NoError(t, err)
	dinner, err := queries.CreateOutfit(ctxA, db.CreateOutfitParams{UserID: a, Name: "Dinner", ItemIds: []uuid.UUID{coat.ID}, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
	dinnerEntry, err := wearStore.SetOutfitDay(ctxA, service.SetOutfitDayParams{Day: sharedDay, OutfitID: dinner.ID, Status: service.OutfitDayWorn, Append: true})
	require.NoError(t, err)

	for _, row := range []service.RecordedWeather{
		{UserID: a, Day: day(4), TempMinC: 5, TempMaxC: 12, LocationBasis: service.WeatherHomeAssumed},
		{UserID: a, Day: sharedDay, TempMinC: -4, TempMaxC: 3, LocationBasis: service.WeatherHomeDaily},
		{UserID: a, Day: day(18), TempMinC: 2, TempMaxC: 9, LocationBasis: service.WeatherTrip},
		{UserID: b, Day: day(20), TempMinC: -20, TempMaxC: 30, LocationBasis: service.WeatherHomeDaily},
	} {
		row.PrecipitationMM = 4.1
		row.WeatherCode = 61
		row.Latitude, row.Longitude = 53.8, -1.55
		row.Timezone, row.LocationName = "Europe/London", "Leeds"
		row.Source = service.WeatherArchive
		ctx := ctxA
		if row.UserID == b {
			ctx = ctxB
		}
		require.NoError(t, weather.InsertDayWeather(ctx, row))
	}
	require.NoError(t, settings.SetUnits(ctxA, a, service.UnitsImperial))

	got, err := wears.ItemHistory(ctxA, coat.ID)
	require.NoError(t, err)

	wantCoat := &service.CoatThermometer{MinC: -4, MaxC: 12, Days: 3}
	assert.Equal(t, service.UnitsImperial, got.Units)
	assert.Equal(t, wantCoat, got.Coat)
	require.Len(t, got.Wears, 5)
	highs := map[string][]float64{}
	for _, w := range got.Wears {
		if w.Weather != nil {
			key := w.WornOn.Format(time.DateOnly)
			highs[key] = append(highs[key], w.Weather.TempMaxC)
			assert.Equal(t, a, w.Weather.UserID)
		}
	}
	assert.Equal(t, map[string][]float64{"2026-12-04": {12}, "2026-12-10": {3, 3}, "2026-12-18": {9}}, highs)

	require.NoError(t, wearStore.ClearCalendarEntry(ctxA, service.EntryRef{Day: sharedDay, ID: workEntry.ID}))
	got, err = wears.ItemHistory(ctxA, coat.ID)
	require.NoError(t, err)

	assert.Equal(t, wantCoat, got.Coat)
	require.Len(t, got.Wears, 4)
	var sharedWears []service.WearEvent
	for _, w := range got.Wears {
		if w.WornOn.Equal(sharedDay) {
			sharedWears = append(sharedWears, w)
		}
	}
	require.Len(t, sharedWears, 1)
	assert.Equal(t, "Dinner", sharedWears[0].OutfitName)
	require.NotNil(t, sharedWears[0].Weather)
	assert.Equal(t, 3.0, sharedWears[0].Weather.TempMaxC)

	require.NoError(t, wearStore.ClearCalendarEntry(ctxA, service.EntryRef{Day: sharedDay, ID: dinnerEntry.ID}))
	got, err = wears.ItemHistory(ctxA, coat.ID)
	require.NoError(t, err)

	assert.Nil(t, got.Coat)
	assert.Len(t, got.Wears, 3)
	for _, w := range got.Wears {
		assert.False(t, w.WornOn.Equal(sharedDay))
	}
	left, err := weather.ListDayWeatherByDays(ctxA, service.WeatherDaysInput{UserID: a, Days: []time.Time{sharedDay}})
	require.NoError(t, err)
	assert.Len(t, left, 1)
}
