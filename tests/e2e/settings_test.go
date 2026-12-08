package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

// Not parallel: smocker mocks are global and reset per test.
func TestE2ESettings_WeatherLocation(t *testing.T) {
	page := setupTestWithLogin(t, "settings-location@example.com")
	setupSmockerMocks(t, "docker/smocker/geocoding.yaml")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)

	location := page.Locator("#weather-location")
	city := page.GetByLabel("City")
	save := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save location"})

	// Start clean: the e2e DB persists between runs.
	if clear := location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}); mustCount(t, clear) > 0 {
		require.NoError(t, clear.Click())
	}
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))

	require.NoError(t, city.Fill("Nowhereville"))
	require.NoError(t, save.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("couldn't find that place"))
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))

	require.NoError(t, city.Fill("London"))
	require.NoError(t, save.Click())
	require.NoError(t, expect.Locator(location).ToContainText("London, England, United Kingdom"))
	require.NoError(t, expect.Locator(city).ToHaveValue(""))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	require.NoError(t, expect.Locator(location).ToContainText("London, England, United Kingdom"))

	require.NoError(t, location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}).Click())
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))
}

func mustCount(t *testing.T, l playwright.Locator) int {
	t.Helper()

	n, err := l.Count()
	require.NoError(t, err)
	return n
}
