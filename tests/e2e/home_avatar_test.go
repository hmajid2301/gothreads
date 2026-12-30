package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EHomeAvatarDressesFromTheDayEditor(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-avatar@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedOutfitWithItems(t, email, "Market Run", "bomber", "white-tee", "dark-jeans")

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	avatar := page.Locator("#home-avatar")
	require.NoError(t, expect.Locator(avatar).ToHaveAttribute("aria-label", "Your gopher holding an empty hanger: nothing planned for today yet."))
	require.NoError(t, expect.Locator(avatar.Locator("svg[role=img]")).ToBeVisible())
	_, err := page.Evaluate(`() => { window.homeAvatarPage = true }`)
	require.NoError(t, err)

	require.NoError(t, avatar.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dress me?"}).Click())
	pane := page.Locator("#day-editor")
	require.NoError(t, expect.Locator(pane).ToContainText(utcDay(0).Format("Monday 2 January")))
	tickOutfit(t, pane, "Market Run")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (1)", Exact: playwright.Bool(true)}).Click())

	require.NoError(t, expect.Locator(avatar).ToHaveAttribute("aria-label", "Your gopher wearing today's outfit: Rust Bomber Jacket, White Crew Tee and Dark Straight Jeans."))
	require.NoError(t, expect.Locator(avatar.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dress me?"})).ToHaveCount(0))
	samePage, err := page.Evaluate(`() => window.homeAvatarPage === true`)
	require.NoError(t, err)
	assert.Equal(t, true, samePage, "the home page reloaded instead of refreshing the gopher")
}

func TestE2EHomeAvatarKeepsTheHeadingStillInTheRain(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-avatar-rain@example.com")
	page := setupTestWithLogin(t, email)
	now := pinNow(t, page)
	setupSmockerMocks(t, "docker/smocker/geocoding.yaml")
	registerSmockerMocks(t, forecastMocks(now))
	seedOutfitWithItems(t, email, "Market Run", "bomber", "white-tee", "dark-jeans")
	logOutfitsOn(t, page, now, "Market Run")
	widths := []int{1440, 390}

	dry := make(map[int]float64, len(widths))
	for _, width := range widths {
		dry[width] = homeHeadingY(t, page, width, "Your gopher wearing")
	}
	require.NoError(t, expect.Locator(page.Locator("#home-avatar-location")).ToHaveAttribute("href", "/settings"))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	expandSettingsRow(t, page, "weather")
	require.NoError(t, page.GetByLabel("City").Fill("London"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save location"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#weather-location")).ToContainText("London, England, United Kingdom"))

	for _, width := range widths {
		assert.InDelta(t, dry[width], homeHeadingY(t, page, width, "Your gopher under an umbrella"), 0.5, "the heading moved with the weather at %dpx", width)
	}
}

func homeHeadingY(t *testing.T, page playwright.Page, width int, label string) float64 {
	t.Helper()

	require.NoError(t, page.SetViewportSize(width, 1000))
	gotoAndWait(t, page, webappURL+"/")
	require.NoError(t, expect.Locator(page.Locator("#home-avatar")).ToHaveAttribute("aria-label", regexp.MustCompile(fmt.Sprintf("^%s", label))))
	box, err := page.GetByRole("heading", playwright.PageGetByRoleOptions{Level: playwright.Int(1)}).BoundingBox()
	require.NoError(t, err)
	return box.Y
}
