package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

// Not parallel: smocker mocks are global and reset per test.
func TestE2EBuilderWeather(t *testing.T) {
	page := setupTestWithLogin(t, "builder-weather@example.com")
	setupSmockerMocks(t, "docker/smocker/builder_weather.yaml")

	// No location yet: the builder prompts to set one.
	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	location := page.Locator("#weather-location")
	if clear := location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}); mustCount(t, clear) > 0 {
		require.NoError(t, clear.Click())
		require.NoError(t, expect.Locator(location).ToContainText("No location set"))
	}

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	badge := page.Locator("#weather-badge")
	require.NoError(t, expect.Locator(badge).ToContainText("Set your location"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToHaveCount(1), "badge must not replace the toast container")

	// Save London, then the builder shows today's weather.
	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	require.NoError(t, page.GetByLabel("City").Fill("London"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save location"}).Click())
	require.NoError(t, expect.Locator(location).ToContainText("London, England, United Kingdom"))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	require.NoError(t, expect.Locator(badge).ToContainText("Rain, 7–10°C"))
	require.NoError(t, expect.Locator(badge).ToContainText("45% rain"))
	require.NoError(t, expect.Locator(badge.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "London, England, United Kingdom"})).ToHaveAttribute("href", "/settings"))

	// The suggestion prompt carries the weather: the smocker chat mock only
	// matches when it does.
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Dress with AI"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#outfit-name")).ToHaveValue("Rainy Day Layers"))
}
