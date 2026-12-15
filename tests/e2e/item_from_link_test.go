package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AddFromLink(t *testing.T) {
	page := setupTestWithLogin(t, fmt.Sprintf("item-from-link-%d@example.com", time.Now().UnixNano()))
	registerSmockerMocks(t, productPageMocks)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/from-link", webappURL))
	waitForAlpine(t, page)

	links := smockerURL("/products/oxford-shirt") + "\n" + smockerURL("/products/missing")
	require.NoError(t, page.Locator(`textarea[name="urls"]`).Fill(links))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())
	require.NoError(t, expect.Locator(page.GetByText("Importing in the background")).ToBeVisible())

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	waitForAlpine(t, page)

	dock := page.Locator("#item-upload-queue-panel")
	failed := dock.Locator("li", playwright.LocatorLocatorOptions{HasText: "Couldn't read that page"})
	require.NoError(t, expect.Locator(failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Retry"})).ToBeVisible())

	done := dock.Locator("li", playwright.LocatorLocatorOptions{HasText: "Oxford Shirt"})
	require.NoError(t, expect.Locator(done).ToContainText("Added without a photo"))
	require.NoError(t, expect.Locator(done).ToContainText("Draft"))
	require.NoError(t, done.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Review"}).Click())

	require.NoError(t, expect.Locator(page.Locator(`input[name="name"]`)).ToHaveValue("Oxford Shirt"))
	require.NoError(t, expect.Locator(page.Locator(`input[name="brand"]`)).ToHaveValue("Uniqlo"))
	require.NoError(t, expect.Locator(page.GetByText("This item was imported and hasn't been checked yet")).ToBeVisible())

	category := page.Locator(`select[name="category"]`)
	if value, err := category.InputValue(); err == nil && value == "" {
		_, err := category.SelectOption(playwright.SelectOptionValues{Values: &[]string{"Tops"}})
		require.NoError(t, err)
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	} else {
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Mark as done"}).Click())
	}
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Oxford Shirt"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("main").GetByText("Draft", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToHaveCount(0))
}

func TestE2EItem_AddFromLinkBlockedPage(t *testing.T) {
	page := setupTestWithLogin(t, fmt.Sprintf("item-from-link-blocked-%d@example.com", time.Now().UnixNano()))
	registerSmockerMocks(t, blockedProductPageMocks)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/from-link", webappURL))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator(`textarea[name="urls"]`).Fill(smockerURL("/products/walled")))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())
	require.NoError(t, expect.Locator(page.GetByText("Importing in the background")).ToBeVisible())

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	waitForAlpine(t, page)

	dock := page.Locator("#item-upload-queue-panel")
	failed := dock.Locator("li", playwright.LocatorLocatorOptions{HasText: "This shop blocks automatic reading"})
	require.NoError(t, failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Paste page source"}).Click())
	require.NoError(t, failed.Locator(`textarea[name="page_html"]`).Fill(
		`<html><head><script type="application/ld+json">{"@type":"Product","name":"Walled Jacket","brand":"Fortress","category":"Outerwear"}</script></head></html>`,
	))
	require.NoError(t, failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Read pasted page"}).Click())

	done := dock.Locator("li", playwright.LocatorLocatorOptions{HasText: "Walled Jacket"})
	require.NoError(t, expect.Locator(done).ToContainText("Added without a photo"))
	require.NoError(t, done.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Review"}).Click())
	require.NoError(t, expect.Locator(page.Locator(`input[name="brand"]`)).ToHaveValue("Fortress"))
}

const blockedProductPageMocks = `
- request:
    method: GET
    path: /products/alno
  response:
    status: 429
    body: local_rate_limited
- request:
    method: GET
    path: /products/alno.oembed
  response:
    status: 200
    headers:
      Content-Type: text/plain
    body: '{"title":"Alnö Monochrome II","brand":"Myrqvist","description":"<p>Suede sneaker.</p>","offers":[{"price":249.0,"currency_code":"EUR"}]}'
- request:
    method: GET
    path: /products/walled
  response:
    status: 403
    body: blocked
`
