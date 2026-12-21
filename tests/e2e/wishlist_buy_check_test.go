package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWishlistBuyCheck(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("buy-check-%s@example.com", uuid.Must(uuid.NewV4())))
	jeansID := createItemReturningID(t, page, itemSeed{Name: "Selvedge jeans", Category: "Bottoms"})
	saveMySizeViaAPI(t, page)
	registerSmockerMocks(t, fmt.Sprintf(buyCheckMocks, jeansID))

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	waitForAlpine(t, page)

	require.NoError(t, page.GetByText("Check a shop link", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.GetByLabel("Should I buy this? Paste a shop link").Fill(smockerURL("/products/linen-shirt")))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Check a link"}).Click())

	card := page.Locator(`article`).First()
	panel := card.Locator(`section[aria-label="Buy check"]`)
	require.NoError(t, card.Locator(`details:has(form[action$="/brand"]) > summary`).Click())
	brand := card.GetByLabel("Listing brand")
	require.NoError(t, brand.Fill("Draft brand"))

	require.NoError(t, expect.Locator(panel.GetByText("Buy", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible(
		playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(30000)},
	))
	require.NoError(t, expect.Locator(panel).ToContainText("Size: M"))
	require.NoError(t, expect.Locator(panel).ToContainText("Works with"))
	require.NoError(t, expect.Locator(panel.Locator(fmt.Sprintf(`a[href="/items/%s"]`, jeansID))).ToBeVisible())
	require.NoError(t, expect.Locator(panel).ToContainText("per wear"))
	require.NoError(t, expect.Locator(card.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Linen Shirt"})).ToBeVisible())
	require.NoError(t, expect.Locator(brand).ToHaveValue("Draft brand"))
	require.NoError(t, expect.Locator(panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Re-check"})).ToBeVisible())
}

func createItemReturningID(t *testing.T, page playwright.Page, item itemSeed) string {
	t.Helper()

	result, err := page.Evaluate(fmt.Sprintf(`async () => {
		const resp = await fetch('%s/items', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ name: %q, category: %q })
		});
		return (await resp.json()).id;
	}`, webappURL, item.Name, item.Category))
	require.NoError(t, err)
	id, ok := result.(string)
	require.True(t, ok, "expected item id, got %T", result)
	return id
}

func saveMySizeViaAPI(t *testing.T, page playwright.Page) {
	t.Helper()

	result, err := page.Evaluate(fmt.Sprintf(`async () => {
		const resp = await fetch('%s/sizes/mine', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ category: 'Tops', system: 'letter', value: 'M' })
		});
		return resp.status;
	}`, webappURL))
	require.NoError(t, err)
	require.EqualValues(t, 200, result)
}

const buyCheckMocks = `
- request:
    method: GET
    path: /products/linen-shirt
  response:
    status: 200
    headers:
      Content-Type: text/html; charset=utf-8
    body: >
      <html><head><title>Linen Shirt | Shop</title>
      <script type="application/ld+json">{"@type":"Product","name":"Linen Shirt","brand":{"name":"Uniqlo"},"category":"Tops","offers":{"price":"40.00","priceCurrency":"GBP"}}</script>
      </head><body><a href="/size-guide">Size guide</a></body></html>
- request:
    method: GET
    path: /size-guide
  response:
    status: 200
    headers:
      Content-Type: text/html; charset=utf-8
    body: >
      <html><body><h1>Size guide</h1><table><tr><th>Size</th><th>Chest (cm)</th></tr>
      <tr><td>S</td><td>92</td></tr><tr><td>M</td><td>100</td></tr><tr><td>L</td><td>108</td></tr></table></body></html>
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Should I buy this?
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-buy","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"verdict\":\"buy\",\"reason\":\"Fills a gap in your summer tops.\",\"size\":{\"value\":\"M\",\"system\":\"letter\",\"confidence\":\"high\",\"why\":\"Chest 100cm matches your usual M.\"},\"pairs_with\":[\"%s\"],\"similar_to\":[],\"notes\":[\"Linen creases easily.\"]}"},"finish_reason":"stop"}]}
`
