package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitEditBackShowsOnePage(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("back-outfit@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	href, err := page.Locator("a[data-nav-card]", playwright.PageLocatorOptions{HasText: "Saturday Market Run"}).GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, href))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit outfit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*/edit", webappURL)))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Editing outfit", Exact: playwright.Bool(false)})).ToBeVisible())

	_, err = page.GoBack()
	require.NoError(t, err)
	waitForAlpine(t, page)

	// Back restores exactly the outfit page: no builder, no leftover modal backdrop.
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Saturday Market Run"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Changes"})).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.GetByRole("alertdialog")).ToHaveCount(0))
	assertNoVisibleBackdrop(t, page)

	_, err = page.GoForward()
	require.NoError(t, err)
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Changes"})).ToBeVisible())
}

func TestE2EItemEditBackShowsOnePage(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("back-item@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Rust Bomber Jacket')").First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, href))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/items/*/edit", webappURL)))
	waitForAlpine(t, page)

	_, err = page.GoBack()
	require.NoError(t, err)
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Rust Bomber Jacket"})).ToBeVisible())
	assertNoVisibleBackdrop(t, page)
}

func TestE2EBackAfterBoostedNavIsNotDimmed(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("back-dim@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Rust Bomber Jacket')").First().Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/items/*", webappURL)))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Rust Bomber Jacket"})).ToBeVisible())

	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL)))
	waitForAlpine(t, page)

	assertNoVisibleBackdrop(t, page)
}

func assertNoVisibleBackdrop(t *testing.T, page playwright.Page) {
	t.Helper()
	require.NoError(t, expect.Locator(page.Locator("#main")).ToHaveCSS("opacity", "1"), "page content is dimmed")
	require.NoError(t, expect.Locator(page.GetByRole("progressbar", playwright.PageGetByRoleOptions{Name: "Page loading"})).ToBeHidden())
	for _, sel := range []string{".bg-ink\\/40:visible", ".bg-black\\/50:visible", ".bg-ink\\/50:visible", ".backdrop-blur-sm:visible"} {
		require.NoError(t, expect.Locator(page.Locator(sel)).ToHaveCount(0), "visible backdrop %s", sel)
	}
}
