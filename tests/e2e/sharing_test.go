package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESharing_CreateAndRevokeLink(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "sharing-links@example.com")
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Link Shirt "+suffix, "Link Outfit "+suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByText("Share an outfit from its page.")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("button:has-text('Create link')")).ToHaveCount(0))

	openOutfit(t, page, outfitName)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Share", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.Locator("#share-outfit input[name='label']").Fill("For Sam "+suffix))
	require.NoError(t, page.Locator("#share-outfit button:has-text('Create outfit link')").Click())
	row := page.Locator(fmt.Sprintf("#share-links li:has-text('For Sam %s')", suffix))
	require.NoError(t, expect.Locator(row.Locator("input[aria-label='Share link']")).ToHaveValue(regexp.MustCompile(`/s/[A-Za-z0-9_-]{43}$`)))

	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, expect.Locator(row).ToBeVisible())
	require.NoError(t, expect.Locator(row).ToContainText("Outfit: "+outfitName))
	require.NoError(t, expect.Locator(row).ToContainText("Expires"))
	require.NoError(t, expect.Locator(row.Locator("input[aria-label='Share link']")).ToHaveCount(0))

	require.NoError(t, row.Locator("button:has-text('Revoke')").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Link revoked"))
	require.NoError(t, expect.Locator(row).ToHaveCount(0))
}

func TestE2ESharing_OutfitLinkIsReadOnly(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, "sharing-owner@example.com")
	owner.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Shared Shirt "+suffix, "Shared Weekend "+suffix
	createItemViaAPI(t, owner, itemName, "Tops")
	createOutfitViaUI(t, owner, outfitName, itemName)
	shareURL := createOutfitShareLink(t, owner, outfitName)

	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/outfits/[0-9a-f-]+$`)))
	main := viewer.Locator("main")
	require.NoError(t, expect.Locator(viewer.Locator("body")).ToContainText("read-only"))
	require.NoError(t, expect.Locator(main.Locator("h1")).ToHaveText(outfitName))
	require.NoError(t, expect.Locator(main).ToContainText(itemName))
	require.NoError(t, expect.Locator(main.Locator("a")).ToHaveCount(0))
	require.NoError(t, expect.Locator(viewer.Locator("button:has-text('Delete')")).ToHaveCount(0))

	token := strings.TrimPrefix(regexp.MustCompile(`/s/[^/]+`).FindString(shareURL), "/s/")
	for _, path := range []string{"/wardrobe", "/outfits", "/items/" + suffix} {
		resp, err := viewer.Goto(fmt.Sprintf("%s/s/%s%s", webappURL, token, path))
		require.NoError(t, err)
		require.Equal(t, 404, resp.Status(), path)
		require.NoError(t, expect.Locator(viewer.Locator("h1")).ToHaveText("This link isn't available"))
	}

	gotoAndWait(t, owner, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, owner.Locator("#share-links li button:has-text('Revoke')").First().Click())
	require.NoError(t, expect.Locator(owner.Locator("#toast-container")).ToContainText("Link revoked"))

	resp, err := viewer.Goto(shareURL)
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	require.NoError(t, expect.Locator(viewer.Locator("h1")).ToHaveText("This link isn't available"))
}

func newAnonymousPage(t *testing.T) playwright.Page {
	t.Helper()

	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		IgnoreHttpsErrors: playwright.Bool(true),
		ColorScheme:       playwright.ColorSchemeLight,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = ctx.Close() })

	page, err := ctx.NewPage()
	require.NoError(t, err)
	page.SetDefaultTimeout(30000)
	return page
}

func createOutfitViaUI(t *testing.T, page playwright.Page, name, itemName string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	itemID := strings.TrimPrefix(href, "/items/")

	result, err := page.Evaluate(fmt.Sprintf(`async () => {
		const resp = await fetch('%s/outfits', {
			method: 'POST',
			body: new URLSearchParams({ name: %q, item_ids: %q })
		});
		return resp.status;
	}`, webappURL, name, itemID))
	require.NoError(t, err)
	require.InDelta(t, 200, result, 0)
}

func openOutfit(t *testing.T, page playwright.Page, name string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	require.NoError(t, page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", name)).First().Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	waitForAlpine(t, page)
}

func createOutfitShareLink(t *testing.T, page playwright.Page, outfitName string) string {
	t.Helper()

	openOutfit(t, page, outfitName)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Share", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.Locator("#share-outfit button:has-text('Create outfit link')").Click())
	input := page.Locator("#share-outfit input[aria-label='Share link']")
	require.NoError(t, expect.Locator(input).ToHaveCount(1))
	url, err := input.InputValue()
	require.NoError(t, err)
	return url
}
