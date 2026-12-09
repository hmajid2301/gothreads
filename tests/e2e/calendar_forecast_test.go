package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

// Not parallel: smocker mocks are global and reset per test.
func TestE2ECalendarForecast(t *testing.T) {
	page := setupTestWithLogin(t, "calendar-forecast@example.com")
	registerSmockerMocks(t, forecastMocks(time.Now().UTC()))

	createItemViaAPI(t, page, "Forecast Test Shirt", "Tops")
	createOutfitViaUI(t, page, "Rainy Plan", "Forecast Test Shirt")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	require.NoError(t, page.GetByLabel("City").Fill("London"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save location"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#weather-location")).ToContainText("London, England, United Kingdom"))

	// Three days out is planned and inside the forecast window.
	day := time.Now().UTC().AddDate(0, 0, 3)
	date := day.Format(time.DateOnly)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator(fmt.Sprintf("#day-%s button", date)).Click())
	editor := page.Locator("#day-editor")
	require.NoError(t, expect.Locator(editor).ToContainText("Forecast: Rain, 7–10°C, 45% chance of rain"))
	_, err := editor.Locator("select[name='outfit_id']").SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Rainy Plan"}})
	require.NoError(t, err)
	require.NoError(t, editor.Locator("button[type='submit']").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned Rainy Plan"))

	// Saving reloads the badges, and a fresh page load shows them too.
	badge := page.Locator("#forecast-" + date)
	require.NoError(t, expect.Locator(badge).ToHaveText("🌧️ 10°"))
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	require.NoError(t, expect.Locator(badge).ToHaveText("🌧️ 10°"))
}

// forecastMocks is London geocoding plus a rainy week-long forecast starting
// at today, so dates line up with the calendar whenever the test runs.
func forecastMocks(today time.Time) string {
	days := make([]string, 7)
	for i := range days {
		days[i] = fmt.Sprintf("%q", today.AddDate(0, 0, i).Format(time.DateOnly))
	}
	repeat := func(v string) string { return strings.TrimSuffix(strings.Repeat(v+",", 7), ",") }

	return fmt.Sprintf(`
- request:
    method: GET
    path: /v1/search
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"results":[{"name":"London","latitude":51.50853,"longitude":-0.12574,"admin1":"England","country":"United Kingdom"}]}
- request:
    method: GET
    path: /v1/forecast
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"daily":{"time":[%s],"weather_code":[%s],"temperature_2m_max":[%s],"temperature_2m_min":[%s],"precipitation_probability_max":[%s]}}
`, strings.Join(days, ","), repeat("61"), repeat("9.9"), repeat("6.8"), repeat("45"))
}
