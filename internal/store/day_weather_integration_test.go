package store_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationDayWeatherRLS(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	a, b := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), a), authContext(t.Context(), b)
	weather := store.NewDayWeatherStore(pool)
	reader := service.NewRecordedWeatherService(weather)
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	first := service.RecordedWeather{
		UserID: a, Day: day, TempMinC: 2, TempMaxC: 9, PrecipitationMM: 4.1,
		WeatherCode: 61, Latitude: 51, Longitude: 0, Timezone: "Europe/London", LocationName: "London",
		LocationBasis: service.WeatherHomeDaily, Source: service.WeatherPastForecast,
	}
	second := first
	second.UserID, second.TempMaxC = b, 13

	var role string
	var forced bool
	require.NoError(t, pool.QueryRow(ctxA, `SELECT current_user, relforcerowsecurity FROM pg_class WHERE oid = 'day_weather'::regclass`).Scan(&role, &forced))
	require.Equal(t, "gothreads_app_user", role)
	require.True(t, forced)
	require.NoError(t, weather.InsertDayWeather(ctxA, first))
	require.NoError(t, weather.InsertDayWeather(ctxB, second))
	assertWeatherPolicyDenial(t, weather.InsertDayWeather(ctxB, first))
	assertWeatherPolicyDenial(t, weather.InsertDayWeather(t.Context(), second))

	unused := first
	unused.Day = day.AddDate(0, 0, 1)
	assertWeatherPolicyDenial(t, weather.InsertDayWeather(ctxB, unused))
	unused.UserID = b
	assertWeatherPolicyDenial(t, weather.InsertDayWeather(t.Context(), unused))

	retry := first
	retry.TempMaxC = 20
	require.NoError(t, weather.InsertDayWeather(ctxA, retry))

	for _, tt := range []struct {
		name          string
		owner, viewer bool
	}{
		{"owner", true, true}, {"other owner", false, true}, {"anonymous", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			if tt.owner {
				ctx = authContext(ctx, a)
			} else if tt.viewer {
				ctx = authContext(ctx, b)
			}

			got, err := reader.ByDays(ctx, service.WeatherDaysInput{UserID: a, Days: []time.Time{day, day, day.AddDate(0, 0, 1)}})
			require.NoError(t, err)
			byRange, err := reader.ByRange(ctx, service.WeatherRangeInput{UserID: a, From: day, Through: day})
			require.NoError(t, err)

			assert.Equal(t, got, byRange)
			if tt.owner {
				require.Len(t, got, 1)
				row := got[day]
				require.False(t, row.FetchedAt.IsZero())
				row.FetchedAt = time.Time{}
				assert.Equal(t, first, row)
				return
			}
			assert.Empty(t, got)
			for _, query := range []string{`UPDATE day_weather SET temp_max_c = 99 WHERE user_id = $1`, `DELETE FROM day_weather WHERE user_id = $1`} {
				tag, err := pool.Exec(ctx, query, a)
				require.NoError(t, err)
				assert.Zero(t, tag.RowsAffected())
			}
		})
	}

	_, err := pool.Exec(ctxA, `UPDATE day_weather SET user_id = $2, day = $3 WHERE user_id = $1`, a, b, unused.Day)
	assertWeatherPolicyDenial(t, err)

	tag, err := pool.Exec(ctxB, `DELETE FROM day_weather WHERE user_id = $1`, b)
	require.NoError(t, err)
	assert.EqualValues(t, 1, tag.RowsAffected())

	_, err = db.New(pool).DeleteCurrentUser(ctxA, fmt.Sprintf("%s@test.com", a))
	require.NoError(t, err)
	got, err := reader.ByRange(ctxA, service.WeatherRangeInput{UserID: a, From: day, Through: day})
	require.NoError(t, err)
	assert.Empty(t, got)
}

func assertWeatherPolicyDenial(t *testing.T, err error) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42501", pgErr.Code)
}
