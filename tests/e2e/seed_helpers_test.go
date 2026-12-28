package e2e

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func resolveUser(t *testing.T, email string) service.User {
	t.Helper()
	user, err := store.NewUserStore(db.New(seedPool)).GetUserByOAuthSub(t.Context(), email)
	require.NoErrorf(t, err, "resolve seed user %q", email)
	return user
}

func seedUser(t *testing.T, email string) {
	t.Helper()
	require.NoError(t, seed.Load(t.Context(), seedPool, seedS3, resolveUser(t, email).ID))
}

func backdateItems(t *testing.T, email string, days int) {
	t.Helper()
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err := seedPool.Exec(ctx, `UPDATE items SET created_at = created_at - make_interval(days => $2) WHERE user_id = $1`, user.ID, days)
	require.NoError(t, err)
}

func seedItem(t *testing.T, email, key string) {
	t.Helper()
	_, err := seed.LoadItems(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, key)
	require.NoError(t, err)
}

func seedOutfit(t *testing.T, email, key string) {
	t.Helper()
	_, err := seed.LoadOutfits(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, key)
	require.NoError(t, err)
}

func seedYear(t *testing.T, email string) {
	t.Helper()
	seedUser(t, email)
	require.NoError(t, seed.LoadYear(t.Context(), seed.LoadYearInput{Pool: seedPool, UserID: resolveUser(t, email).ID, Today: time.Now()}))
}

func seedCompletedYear(t *testing.T, email string) int {
	t.Helper()
	seedUser(t, email)
	user := resolveUser(t, email)
	lastYear := time.Now().UTC().Year() - 1
	end := time.Date(lastYear, time.December, 31, 0, 0, 0, 0, time.UTC)
	require.NoError(t, seed.LoadYear(t.Context(), seed.LoadYearInput{Pool: seedPool, UserID: user.ID, Today: end}))

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err := seedPool.Exec(ctx, `UPDATE items SET left_on = $2 WHERE user_id = $1 AND archived_at IS NOT NULL`, user.ID, end)
	require.NoError(t, err)
	return lastYear
}

func logWear(t *testing.T, email string, day time.Time) {
	t.Helper()
	logWearDays(t, yearWeatherFixture{email: email, days: []time.Time{day}})
}

func logWearDays(t *testing.T, in yearWeatherFixture) {
	t.Helper()
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: resolveUser(t, in.email).ID, IsAuthenticated: true})
	rows, err := db.New(seedPool).ListItems(ctx, false)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	wears := store.NewWearStore(seedPool)
	for _, day := range in.days {
		_, err := wears.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: rows[0].Item.ID, WornOn: day, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
}

func seedRecordedWeather(t *testing.T, in yearWeatherFixture) {
	t.Helper()
	user := resolveUser(t, in.email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	weather := store.NewDayWeatherStore(seedPool)
	for _, day := range in.days {
		require.NoError(t, weather.InsertDayWeather(ctx, service.RecordedWeather{
			UserID: user.ID, Day: day, TempMinC: 2, TempMaxC: 9, PrecipitationMM: 4.1, WeatherCode: 61,
			Latitude: 51.51, Longitude: -0.13, Timezone: "Europe/London", LocationName: "London",
			LocationBasis: service.WeatherHomeAssumed, Source: service.WeatherArchive,
		}))
	}
}

func setUnits(t *testing.T, email string, units service.Units) {
	t.Helper()
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	require.NoError(t, store.NewSettingsStore(db.New(seedPool)).SetUnits(ctx, user.ID, units))
}

type yearWeatherFixture struct {
	email string
	days  []time.Time
}
