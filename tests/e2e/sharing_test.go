package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESharing_CreateAndRevokeLink(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "sharing-links@example.com")
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })

	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#share-links-empty")).ToBeVisible())

	require.NoError(t, page.Locator("input[name='label']").Fill("For Sam"))
	require.NoError(t, page.Locator("button:has-text('Create link')").Click())

	row := page.Locator("#share-links li:has-text('For Sam')")
	require.NoError(t, expect.Locator(row).ToContainText("Expires"))
	require.NoError(t, expect.Locator(row.Locator("input[aria-label='Share link']")).ToHaveValue(regexp.MustCompile(`/s/[A-Za-z0-9_-]{43}$`)))
	require.NoError(t, expect.Locator(page.Locator("#share-links-empty")).ToHaveCount(0))

	// The token is shown once: after a reload the link is listed without it.
	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, expect.Locator(row).ToBeVisible())
	require.NoError(t, expect.Locator(row.Locator("input[aria-label='Share link']")).ToHaveCount(0))

	require.NoError(t, row.Locator("button:has-text('Revoke')").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Link revoked"))
	require.NoError(t, expect.Locator(row).ToHaveCount(0))
}

func TestE2ESharing_PublicLinkIsReadOnly(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, "sharing-owner@example.com")
	owner.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	// Unique names: the e2e database persists between runs.
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Shared Shirt "+suffix, "Shared Weekend "+suffix
	createItemViaAPI(t, owner, itemName, "Tops")
	createOutfitViaUI(t, owner, outfitName, itemName)

	gotoAndWait(t, owner, fmt.Sprintf("%s/sharing", webappURL))
	waitForAlpine(t, owner)
	require.NoError(t, owner.Locator("button:has-text('Create link')").Click())
	urlInput := owner.Locator("#share-links input[aria-label='Share link']")
	require.NoError(t, expect.Locator(urlInput).ToHaveCount(1))
	shareURL, err := urlInput.InputValue()
	require.NoError(t, err)

	// A fresh browser context has no session: the link works without login.
	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/wardrobe$`)))
	require.NoError(t, expect.Locator(viewer.Locator("body")).ToContainText("read-only"))
	card := viewer.Locator(fmt.Sprintf("#wardrobe-grid a:has-text('%s')", itemName))
	require.NoError(t, expect.Locator(card).ToBeVisible())
	require.NoError(t, expect.Locator(viewer.Locator("text=Add Item")).ToHaveCount(0))

	require.NoError(t, card.Click())
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/items/[0-9a-f-]+$`)))
	require.NoError(t, expect.Locator(viewer.Locator("h2")).ToHaveText(itemName))
	require.NoError(t, expect.Locator(viewer.Locator("button:has-text('Wear It Today')")).ToHaveCount(0))

	require.NoError(t, viewer.Locator("nav[aria-label='Shared wardrobe'] a:has-text('Outfits')").Click())
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/outfits$`)))
	require.NoError(t, viewer.Locator(fmt.Sprintf("#outfits-grid a:has-text('%s')", outfitName)).Click())
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/outfits/[0-9a-f-]+$`)))
	require.NoError(t, expect.Locator(viewer.Locator(fmt.Sprintf("main a:has-text('%s')", itemName))).ToHaveAttribute("href", regexp.MustCompile(`^/s/[^/]+/items/`)))
	require.NoError(t, expect.Locator(viewer.Locator("button:has-text('Delete')")).ToHaveCount(0))

	// Revoking ends access.
	gotoAndWait(t, owner, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, owner.Locator("#share-links li button:has-text('Revoke')").First().Click())
	require.NoError(t, expect.Locator(owner.Locator("#toast-container")).ToContainText("Link revoked"))

	resp, err := viewer.Goto(shareURL)
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	require.NoError(t, expect.Locator(viewer.Locator("h1")).ToHaveText("This link isn't available"))
}

// newAnonymousPage opens a page in a fresh browser context with no session.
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

// createOutfitViaUI saves an outfit containing the named wardrobe item.
func createOutfitViaUI(t *testing.T, page playwright.Page, name, itemName string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	itemID := strings.TrimPrefix(href, "/items/")

	result, err := page.Evaluate(fmt.Sprintf(`async () => {
		const resp = await fetch('%s/outfits', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ name: %q, item_ids: [%q] })
		});
		return resp.status;
	}`, webappURL, name, itemID))
	require.NoError(t, err)
	require.InDelta(t, 200, result, 0)
}
