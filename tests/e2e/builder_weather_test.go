package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EBuilderWeather(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("builder-weather@example.com"))
	setupSmockerMocks(t, "docker/smocker/geocoding.yaml")
	registerSmockerMocks(t, forecastMocks(time.Now().UTC()))
	setupSmockerMocks(t, "docker/smocker/builder_weather.yaml")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	expandSettingsRow(t, page, "weather")
	location := page.Locator("#weather-location")
	if clear := location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}); mustCount(t, clear) > 0 {
		require.NoError(t, clear.Click())
		require.NoError(t, expect.Locator(location).ToContainText("No location set"))
	}

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	badge := page.Locator("#weather-badge")
	require.NoError(t, expect.Locator(badge).ToContainText("Set your location"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToHaveCount(1), "badge must not replace the toast container")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	expandSettingsRow(t, page, "weather")
	require.NoError(t, page.GetByLabel("City").Fill("London"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save location"}).Click())
	require.NoError(t, expect.Locator(location).ToContainText("London, England, United Kingdom"))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	require.NoError(t, expect.Locator(badge).ToContainText("Rain, 7–10°C"))
	require.NoError(t, expect.Locator(badge).ToContainText("45% rain"))
	require.NoError(t, expect.Locator(badge.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "London, England, United Kingdom"})).ToHaveAttribute("href", "/settings"))

	openBuilderDetails(t, page)
	require.NoError(t, page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "What are you dressing for? (optional)", Exact: playwright.Bool(true)}).Fill("Keep me dry on my commute"))
	dress := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Finish with AI", Exact: playwright.Bool(true)})
	require.NoError(t, dress.Click())
	// The mock only answers when the prompt carries the weather, and with no items, so reaching the empty-suggestion message proves the weather was sent.
	require.NoError(t, expect.Locator(page.Locator("p[role='status']", playwright.PageLocatorOptions{HasText: "AI couldn't find a good combination this time."})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByText("Thinking…")).ToBeHidden(), "suggestion event must reset the loading state inside the builder")
	require.NoError(t, expect.Locator(dress).ToBeVisible())
	require.NoError(t, expect.Locator(dress).ToBeEnabled())
}
