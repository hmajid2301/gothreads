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
	worn := []time.Time{date(2026, 1, 12), date(2026, 9, 9), today}
	for _, d := range append(worn, worn[0]) {
		_, err := wears.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: coat.ID, WornOn: d, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
	wornOutfit, multiEntry := date(2026, 3, 1), date(2026, 7, 4)
	plannedOnly, skippedOnly := date(2026, 7, 5), date(2026, 7, 6)
	_, err = pool.Exec(ctx, `WITH looks AS (
		INSERT INTO outfits (user_id, name) VALUES ($1, 'Weekend outfit') RETURNING id
	)
	INSERT INTO outfit_days (user_id, worn_on, outfit_id, status, label)
	SELECT $1, entry.day, looks.id, entry.status, entry.label FROM looks CROSS JOIN (VALUES
		($2::date, 'worn', 'Weekend outfit'),
		($3::date, 'planned', 'Morning plan'), ($3::date, 'worn', 'Afternoon'), ($3::date, 'worn', 'Evening'),
		($4::date, 'planned', 'Planned only'), ($5::date, 'planned', 'Plan to skip')
	) AS entry(day, status, label)`, owner, wornOutfit, multiEntry, plannedOnly, skippedOnly)
	require.NoError(t, err)
	require.NoError(t, wears.ClearOutfitDay(ctx, skippedOnly))

	var hasMain bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_attribute WHERE attrelid = 'outfit_days'::regclass AND attname = 'is_main' AND NOT attisdropped
	)`).Scan(&hasMain))
	if hasMain {
		tag, err := pool.Exec(ctx, `UPDATE outfit_days SET is_main = TRUE WHERE user_id = $1 AND worn_on = $2 AND label = 'Morning plan'`, owner, multiEntry)
		require.NoError(t, err)
		require.EqualValues(t, 1, tag.RowsAffected())
	}

	for _, w := range []service.RecordedWeather{
		{Day: date(2026, 1, 12), TempMinC: -4, TempMaxC: 2, LocationBasis: service.WeatherHomeAssumed},
		{Day: wornOutfit, TempMinC: 3, TempMaxC: 9, PrecipitationMM: 4.1, LocationBasis: service.WeatherHomeAssumed},
		{Day: multiEntry, TempMinC: 14, TempMaxC: 24, PrecipitationMM: 1, LocationBasis: service.WeatherTrip},
		{Day: plannedOnly, TempMinC: -20, TempMaxC: 30, PrecipitationMM: 50, LocationBasis: service.WeatherHomeDaily},
		{Day: skippedOnly, TempMinC: -20, TempMaxC: 30, PrecipitationMM: 50, LocationBasis: service.WeatherHomeDaily},
		{Day: date(2026, 5, 5), TempMinC: -20, TempMaxC: 30, PrecipitationMM: 50, LocationBasis: service.WeatherHomeDaily},
	} {
		require.NoError(t, weather.InsertDayWeather(ctx, storedWeather(owner, w)))
	}
	require.NoError(t, weather.InsertDayWeather(otherCtx, storedWeather(other, service.RecordedWeather{
		Day: date(2026, 9, 9), TempMinC: -30, TempMaxC: -10, PrecipitationMM: 20, LocationBasis: service.WeatherHomeDaily,
	})))

	outfits := mocks.NewMockInsightsOutfits(t)
	outfits.EXPECT().ListAllOutfits(mock.Anything).Return(nil, nil)
	svc := service.NewInsightsService(service.NewInsightsServiceInput{
		Store: wears, Items: items, Archived: items, Outfits: outfits, Costs: items,
		History: service.NewRecordedWeatherWithColdWear(weather), Settings: settings,
		Now: func() time.Time { return today.Add(12 * time.Hour) },
	})

	got, err := svc.Year(ctx, 2026)
	require.NoError(t, err)

	require.NoError(t, got.WeatherErr)
	require.NotNil(t, got.Weather)
	assert.Equal(t, 4, got.Weather.Logged, "item and worn-outfit days count once; today, planned and skipped do not")
	assert.Equal(t, 3, got.Weather.Covered, "worn-outfit-only days are covered; the other user's row and non-wear days are ignored")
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

func storedWeather(owner uuid.UUID, w service.RecordedWeather) service.RecordedWeather {
	w.UserID = owner
	w.WeatherCode = 3
	w.Latitude, w.Longitude = 51.51, -0.13
	w.Timezone, w.LocationName = "Europe/London", "London"
	w.Source = service.WeatherArchive
	return w
}
