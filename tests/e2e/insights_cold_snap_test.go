package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestE2EInsightsColdSnapHistory(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		email     string
		weather   bool
		wantNoHis bool
	}{
		{name: "names what was worn last time", email: "cold-snap-history@example.com", weather: true},
		{name: "no recorded weather keeps the forecast card", email: "cold-snap-no-history@example.com", wantNoHis: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			email := uniqueEmail(tt.email)
			page := setupTestWithLogin(t, email)
			seedUser(t, email)
			today := time.Now().UTC().Truncate(24 * time.Hour)
			cold := seedColdSnapHistory(t, coldSnapSeed{email: email, today: today, weather: tt.weather})
			require.NoError(t, page.SetViewportSize(1440, 1000))
			gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))

			row := insightRow(page, "cold_snap")
			require.NoError(t, expect.Locator(row).ToContainText("Your warmest"))
			summary := "Last time it was this cold, you wore the Black Leather Jacket."
			if tt.wantNoHis {
				require.NoError(t, expect.Locator(row).Not().ToContainText("Last time it was this cold"))
				openInsightRow(t, row)
				require.NoError(t, expect.Locator(row.Locator("[data-insight-body]")).Not().ToContainText("Open-Meteo"))
				return
			}
			require.NoError(t, expect.Locator(row.Locator("summary")).ToContainText(summary))

			openInsightRow(t, row)
			history := row.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Last time it was this cold"})
			require.NoError(t, expect.Locator(history).ToContainText(fmt.Sprintf("%s · daily low −6°C", cold.Format("2 Jan 2006"))))
			require.NoError(t, expect.Locator(history).ToContainText("Estimated using your saved home location."))
			require.NoError(t, expect.Locator(history.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Weather data: Open-Meteo"})).ToBeVisible())
			require.NoError(t, expect.Locator(history.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Black Leather Jacket"})).ToBeVisible())
			require.NoError(t, expect.Locator(history).Not().ToContainText("Rust Bomber Jacket"))

			require.NoError(t, menuButton(row, "Snooze a week").Click())
			require.NoError(t, expect.Locator(row).ToHaveCount(0))
			require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Snoozed until"))
			gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))
			require.NoError(t, expect.Locator(insightRow(page, "cold_snap")).ToHaveCount(0))
		})
	}
}

type coldSnapSeed struct {
	email   string
	today   time.Time
	weather bool
}

func seedColdSnapHistory(t *testing.T, in coldSnapSeed) time.Time {
	t.Helper()

	user := resolveUser(t, in.email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	tz := "Europe/Oslo"
	require.NoError(t, db.New(seedPool).UpsertUserLocation(ctx, db.UpsertUserLocationParams{
		UserID: user.ID, LocationName: ptrTo("Tromsø"), Latitude: ptrTo(coldSnapLat), Longitude: ptrTo(18.9553), LocationTimezone: &tz,
	}))
	registerSmockerMocks(t, coldForecastMock(in.today))

	rows, err := db.New(seedPool).ListItems(ctx, false)
	require.NoError(t, err)
	ids := map[string]service.Item{}
	for _, r := range rows {
		ids[r.Item.Name] = service.Item{ID: r.Item.ID}
	}
	cold, mild := in.today.AddDate(0, 0, -1000), in.today.AddDate(0, 0, -5)
	wears := store.NewWearStore(seedPool)
	for _, w := range []struct {
		name string
		on   time.Time
	}{
		{name: "Black Leather Jacket", on: cold},
		{name: "Rust Bomber Jacket", on: mild},
	} {
		_, err := wears.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: ids[w.name].ID, WornOn: w.on, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
	if !in.weather {
		return cold
	}
	weather := store.NewDayWeatherStore(seedPool)
	for _, row := range []struct {
		on    time.Time
		low   float64
		basis service.WeatherLocationBasis
	}{
		{on: cold, low: -6, basis: service.WeatherHomeAssumed},
		{on: mild, low: 8, basis: service.WeatherHomeDaily},
	} {
		require.NoError(t, weather.InsertDayWeather(ctx, service.RecordedWeather{
			UserID: user.ID, Day: row.on, TempMinC: row.low, TempMaxC: row.low + 5, WeatherCode: 3,
			Latitude: coldSnapLat, Longitude: 18.9553, Timezone: tz, LocationName: "Tromsø",
			LocationBasis: row.basis, Source: service.WeatherArchive,
		}))
	}
	return cold
}

const coldSnapLat = 69.6492

func coldForecastMock(today time.Time) string {
	days := make([]string, 9)
	for i := range days {
		days[i] = fmt.Sprintf("%q", today.AddDate(0, 0, i-1).Format(time.DateOnly))
	}
	repeat := func(v string) string {
		values := make([]string, len(days))
		for i := range values {
			values[i] = v
		}
		return strings.Join(values, ",")
	}

	return fmt.Sprintf(`
- request:
    method: GET
    path: /v1/forecast
    query_params:
      latitude: "%.4f"
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"daily":{"time":[%s],"weather_code":[%s],"temperature_2m_max":[%s],"temperature_2m_min":[%s],"precipitation_probability_max":[%s]}}
`, coldSnapLat, strings.Join(days, ","), repeat("71"), repeat("-1"), repeat("-4"), repeat("10"))
}

func ptrTo[T any](v T) *T {
	return &v
}
