//go:build integration

package seed

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationSeedYearWeather(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	owner := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, 'Seed', 'seed:' || $2, 'test')`, owner, owner.String())
	require.NoError(t, err)
	user, err := store.NewUserStore(db.New(pool)).GetUserByEmail(t.Context(), owner.String())
	require.NoError(t, err)
	today := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	in := LoadYearWeatherInput{Pool: pool, User: user, Today: today}

	require.NoError(t, LoadYearWeather(t.Context(), in))
	require.NoError(t, LoadYearWeather(t.Context(), in), "reloading keeps the recorded days")

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	rows, err := service.NewRecordedWeatherService(store.NewDayWeatherStore(pool)).ByRange(ctx, service.WeatherRangeInput{
		UserID: owner, From: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), Through: today,
	})
	require.NoError(t, err)
	assert.Len(t, rows, 360-21, "every past day except the February gap")
	assert.NotContains(t, rows, today)
	assert.NotContains(t, rows, time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC))
	lisbon := rows[time.Date(2026, time.May, 15, 0, 0, 0, 0, time.UTC)]
	assert.Equal(t, "Lisbon", lisbon.LocationName)
	assert.Equal(t, service.WeatherTrip, lisbon.LocationBasis)
	assert.Equal(t, "Europe/Lisbon", lisbon.Timezone)
	assert.Equal(t, service.WeatherHomeAssumed, rows[time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)].LocationBasis)
	assert.Equal(t, service.WeatherHomeDaily, rows[today.AddDate(0, 0, -1)].LocationBasis)
}

func TestIntegrationSeedYearWeatherSkipsExistingRealAccounts(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	owner := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, 'real@example.com', 'Real', $2, 'authentik')`, owner, owner.String())
	require.NoError(t, err)
	user, err := store.NewUserStore(db.New(pool)).GetUserByEmail(t.Context(), "real@example.com")
	require.NoError(t, err)
	today := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)

	require.NoError(t, LoadYearWeather(t.Context(), LoadYearWeatherInput{Pool: pool, User: user, Today: today}))

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	rows, err := service.NewRecordedWeatherService(store.NewDayWeatherStore(pool)).ByRange(ctx, service.WeatherRangeInput{
		UserID: owner, From: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), Through: today,
	})
	require.NoError(t, err)
	assert.Empty(t, rows, "synthetic rows would prevent real collection on these dates")
}
