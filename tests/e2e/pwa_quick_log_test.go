package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EPWAQuickLogTapToLog(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-quick-log@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Quick Oxford " + suffix
	outfitName := "Quick Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, webappURL+"/quick")
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Log today"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#mobile-nav nav[aria-label='Main']")).ToBeVisible(), "the tab bar stays")
	tile := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Or try: %s", outfitName)})
	require.NoError(t, expect.Locator(tile).ToBeVisible())

	require.NoError(t, tile.Click())
	logged := page.Locator("#quick-log").GetByText(fmt.Sprintf("Logged %s", outfitName))
	require.NoError(t, expect.Locator(logged).ToBeVisible())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Undone"))
	require.NoError(t, expect.Locator(tile).ToBeVisible(), "undo brings the tiles back")

	require.NoError(t, tile.Click())
	require.NoError(t, expect.Locator(logged).ToBeVisible())

	gotoAndWait(t, page, webappURL+"/quick")
	require.NoError(t, expect.Locator(page.GetByText(fmt.Sprintf("Logged today: %s", outfitName))).ToBeVisible())

	today := time.Now().UTC().Format(time.DateOnly)
	gotoAndWait(t, page, webappURL+"/calendar")
	cell := page.Locator("#day-" + today)
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cell.Locator("[data-status='worn']")).ToHaveCount(1))
}

func TestE2EPWAInstallPrompt(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-install@example.com"))
	gotoAndWait(t, page, webappURL+"/settings")

	install := page.Locator("main").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Install go threads"})
	require.NoError(t, expect.Locator(install).ToBeHidden(), "hidden until the browser offers install")

	_, err := page.Evaluate(`() => {
		const e = new Event("beforeinstallprompt", { cancelable: true });
		e.prompt = () => { window.__installPrompted = true; };
		window.dispatchEvent(e);
	}`)
	require.NoError(t, err)
	require.NoError(t, expect.Locator(install).ToBeVisible())

	require.NoError(t, install.Click())
	prompted, err := page.Evaluate(`() => window.__installPrompted === true`)
	require.NoError(t, err)
	require.Equal(t, true, prompted)
	require.NoError(t, expect.Locator(install).ToBeHidden(), "a prompt can only be used once")
}
