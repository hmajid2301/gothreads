package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_ArchiveAndUnarchive(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "item-archive@example.com")
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	createItemViaAPI(t, page, "Retired Jacket", "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	card := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Retired Jacket')")
	href, err := card.First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	unarchive := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Unarchive"})
	require.NoError(t, expect.Locator(unarchive).ToBeVisible())

	// Hidden from the closet, listed under Show archived.
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(card).ToHaveCount(0))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Show archived (1)"}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe?archived=1", webappURL)))
	require.NoError(t, expect.Locator(card).ToHaveCount(1))

	// Hidden from the outfit builder.
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText("Retired Jacket"))

	// Unarchive brings it back.
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, unarchive.Click())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)})).ToBeVisible())
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(card).ToHaveCount(1))
}
