package e2e

import (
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
