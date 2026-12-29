package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EPWAUpdate_ToastOnNavigationAndReload(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-update@example.com"))
	gotoAndWait(t, page, webappURL+"/wardrobe")
	toast := page.Locator("#update-toast")

	next := pretendDeploy(t, page)
	require.NoError(t, page.Locator("header a[href='/calendar']").Click())

	require.NoError(t, expect.Locator(toast).ToBeVisible())
	require.NoError(t, expect.Locator(toast).ToContainText("Go Threads has been updated"))
	require.NoError(t, expect.Page(page).ToHaveTitle("Calendar - Go Threads"))

	require.NoError(t, page.Locator("header a[href='/outfits']").Click())
	require.NoError(t, expect.Page(page).ToHaveTitle("Outfits - Go Threads"))
	require.NoError(t, expect.Locator(toast).ToHaveCount(1))

	_, err := page.Evaluate(`() => { window.beforeReload = true }`)
	require.NoError(t, err)
	require.NoError(t, toast.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Reload"}).Click())

	waitForTrue(t, page, trueWait{
		Expression: `() => document.readyState === "complete" && window.beforeReload === undefined`,
		Timeout:    15000,
		Message:    "Reload should do a full page load",
	})
	waitForAlpine(t, page)
	require.Equal(t, webappURL+"/outfits", page.URL())
	require.NoError(t, expect.Locator(toast).ToHaveCount(0))
	headers, err := page.Locator("body").GetAttribute("data-version-headers")
	require.NoError(t, err)
	require.Contains(t, headers, next)

	require.NoError(t, page.Locator("header a[href='/calendar']").Click())
	require.NoError(t, expect.Page(page).ToHaveTitle("Calendar - Go Threads"))
	require.NoError(t, expect.Locator(toast).ToHaveCount(0))
}

func TestE2EPWAUpdate_ToastShowsOncePerPage(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-update-once@example.com"))
	gotoAndWait(t, page, webappURL+"/wardrobe")
	toast := page.Locator("#update-toast")

	pretendDeploy(t, page)
	require.NoError(t, page.Locator("header a[href='/calendar']").Click())
	require.NoError(t, expect.Locator(toast).ToBeVisible())

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dismiss"}).Click())
	require.NoError(t, expect.Locator(toast).ToBeHidden())

	require.NoError(t, page.Locator("header a[href='/outfits']").Click())
	require.NoError(t, expect.Page(page).ToHaveTitle("Outfits - Go Threads"))
	require.NoError(t, expect.Locator(toast).ToBeHidden())
	require.NoError(t, expect.Locator(page.GetByText("Go Threads has been updated")).ToBeHidden())
}

func TestE2EPWAUpdate_ForegroundCheck(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-update-foreground@example.com"))
	gotoAndWait(t, page, webappURL+"/")
	toast := page.Locator("#update-toast")

	_, err := page.Evaluate(`() => document.dispatchEvent(new Event("visibilitychange"))`)
	require.NoError(t, err)
	require.NoError(t, expect.Locator(toast).ToHaveCount(0))

	pretendDeploy(t, page)
	_, err = page.Evaluate(`() => document.dispatchEvent(new Event("visibilitychange"))`)
	require.NoError(t, err)

	require.NoError(t, expect.Locator(toast).ToBeVisible())
	require.NoError(t, expect.Locator(toast).ToContainText("Go Threads has been updated"))
}

// The dev build reads this cookie as its running version, so only this browser sees a new deploy.
func pretendDeploy(t *testing.T, page playwright.Page) string {
	t.Helper()

	next := fmt.Sprintf("e2e%d", time.Now().UnixNano())
	require.NoError(t, page.Context().AddCookies([]playwright.OptionalCookie{{
		Name:  "gothreads_dev_version",
		Value: next,
		URL:   playwright.String(webappURL),
	}}))
	return next
}
