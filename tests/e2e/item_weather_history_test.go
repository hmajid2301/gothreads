package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestE2EItemHistoryWeather(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("item-weather@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	rainy, cold, mild, dry := utcDay(-20), utcDay(-12), utcDay(-6), utcDay(-3)
	coat := seedWornItem(t, wornItemInput{Email: email, Key: "bomber", WornOn: []time.Time{rainy, cold, mild, dry}})
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err := store.NewWearStore(seedPool).MarkItemWashed(ctx, service.MarkWashedInput{ItemID: coat, WashedOn: utcDay(-10)})
	require.NoError(t, err)
	seedDayWeather(t, email,
		weatherRow{Day: rainy, MinC: 4, MaxC: 9, Code: 61, Place: "Leeds", Basis: service.WeatherHomeDaily},
		weatherRow{Day: cold, MinC: -4.4, MaxC: 1, Code: 0, Place: "Leeds", Basis: service.WeatherHomeAssumed},
		weatherRow{Day: mild, MinC: 6, MaxC: 12.2, Code: 3, Place: "Lisbon", Basis: service.WeatherTrip},
	)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s?tab=history", webappURL, coat))
	timeline := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Timeline"})
	coatBox := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Coat thermometer"})
	key := page.Locator("footer[aria-label='Weather key']")

	require.NoError(t, expect.Locator(timeline.Locator("[data-weather]")).ToHaveCount(3))
	rainyRow := timeline.Locator("li[data-kind='wear']", playwright.LocatorLocatorOptions{Has: page.Locator("[title='Daily weather for Leeds']", playwright.PageLocatorOptions{HasText: "☔"})})
	require.NoError(t, expect.Locator(rainyRow).ToContainText("· ☔ 9°"))
	require.NoError(t, expect.Locator(rainyRow).ToContainText("Rain · daily high 9°C"))
	require.NoError(t, expect.Locator(timeline.Locator("[title='Daily weather for Lisbon']")).ToContainText("☁️ 12°"))
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='purchase'] [data-weather]")).ToHaveCount(0))
	require.NoError(t, expect.Locator(coatBox).ToContainText("Worn on days from −4°C to 12°C"))
	require.NoError(t, expect.Locator(coatBox).ToContainText("Based on 3 wear days with weather."))
	require.NoError(t, expect.Locator(key).ToContainText("Celsius"))
	require.NoError(t, expect.Locator(key).ToContainText("Estimated using your saved home location"))
	require.NoError(t, expect.Locator(key.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Weather data: Open-Meteo"})).ToHaveAttribute("href", "https://open-meteo.com/"))
	require.NoError(t, expect.Locator(timeline.Locator("[role='group'][aria-label='Show'] + footer[aria-label='Weather key']")).ToBeVisible())

	washes := timeline.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^Washes`)})
	require.NoError(t, washes.Click())
	require.NoError(t, expect.Locator(rainyRow).ToBeHidden())
	require.NoError(t, expect.Locator(key).ToBeVisible(), "the coat still needs its weather key")

	require.NoError(t, itemTabLink(page, "Overview").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(fmt.Sprintf(`/items/%s$`, coat))))
	require.NoError(t, itemTabLink(page, "History").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=history$`)))
	require.NoError(t, expect.Locator(timeline.Locator("[data-weather]")).ToHaveCount(3))
	require.NoError(t, expect.Locator(coatBox).ToContainText("Worn on days from −4°C to 12°C"))

	gotoAndWait(t, page, fmt.Sprintf("%s/sizes?step=done", webappURL))
	require.NoError(t, page.Locator("#sizes-units").GetByText("in · lb").Click())
	require.NoError(t, expect.Locator(page.Locator("#sizes-units a[aria-current='page']")).ToHaveText("in · lb"))
	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s?tab=history", webappURL, coat))
	require.NoError(t, expect.Locator(rainyRow).ToContainText("· ☔ 48°"))
	require.NoError(t, expect.Locator(rainyRow).ToContainText("Rain · daily high 48°F"))
	require.NoError(t, expect.Locator(coatBox).ToContainText("Worn on days from 24°F to 54°F"))
	require.NoError(t, expect.Locator(key).ToContainText("Fahrenheit"))

	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	remove := timeline.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Remove wear on %s", shortWearDay(mild))})
	require.NoError(t, remove.Click())

	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Wear removed"))
	require.NoError(t, expect.Locator(timeline.Locator("[data-weather]")).ToHaveCount(2))
	require.NoError(t, expect.Locator(coatBox).ToHaveCount(0))
	require.NoError(t, expect.Locator(key).ToBeVisible())

	require.NoError(t, washes.Click())
	require.NoError(t, expect.Locator(key).ToBeHidden())
	require.NoError(t, timeline.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^Wears`)}).Click())
	require.NoError(t, expect.Locator(key).ToBeVisible())
}

func TestE2EItemHistoryWeatherAbsent(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("item-weather-none@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	coat := seedWornItem(t, wornItemInput{Email: email, Key: "bomber", WornOn: []time.Time{utcDay(-9), utcDay(-4), utcDay(-1)}})

	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s?tab=history", webappURL, coat))
	timeline := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Timeline"})

	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='wear']")).ToHaveCount(3))
	require.NoError(t, expect.Locator(timeline.Locator("[data-weather]")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.GetByText("Weather data: Open-Meteo")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Coat thermometer"})).ToHaveCount(0))
}

type wornItemInput struct {
	Email  string
	Key    string
	WornOn []time.Time
}

func seedWornItem(t *testing.T, in wornItemInput) uuid.UUID {
	t.Helper()
	user := resolveUser(t, in.Email)
	ids, err := seed.LoadItems(t.Context(), seedPool, seedS3, user.ID, in.Key)
	require.NoError(t, err)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	for _, on := range in.WornOn {
		_, err := store.NewWearStore(seedPool).CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: ids[in.Key], WornOn: on, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
	return ids[in.Key]
}

type weatherRow struct {
	Day   time.Time
	MinC  float64
	MaxC  float64
	Code  int16
	Place string
	Basis service.WeatherLocationBasis
}

func seedDayWeather(t *testing.T, email string, rows ...weatherRow) {
	t.Helper()
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	weather := store.NewDayWeatherStore(seedPool)
	for _, r := range rows {
		require.NoError(t, weather.InsertDayWeather(ctx, service.RecordedWeather{
			UserID: user.ID, Day: r.Day, TempMinC: r.MinC, TempMaxC: r.MaxC, PrecipitationMM: 0, WeatherCode: r.Code,
			Latitude: 53.8, Longitude: -1.55, Timezone: "Europe/London", LocationName: r.Place,
			LocationBasis: r.Basis, Source: service.WeatherArchive,
		}))
	}
}

func shortWearDay(day time.Time) string {
	if day.Year() != time.Now().UTC().Year() {
		return day.Format("2 Jan 2006")
	}
	return day.Format("2 Jan")
}
