package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_FillFromLink(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("item-product-link@example.com"))
	registerSmockerMocks(t, productPageMocks)

	createItemViaAPI(t, page, "Placeholder Shirt", "Tops")
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Placeholder Shirt')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	openItemEditGroup(t, page, "Size, price & shop link")

	name := page.Locator("#name")
	brand := page.Locator("#brand")
	price := page.Locator("#price")
	fill := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fill from link"})
	link := page.GetByLabel("Shop link")
	toasts := page.Locator("#toast-container")

	require.NoError(t, link.Fill(smockerURL("/products/empty")))
	require.NoError(t, fill.Click())
	require.NoError(t, expect.Locator(toasts).ToContainText("No product details found"))
	require.NoError(t, expect.Locator(brand).ToHaveValue(""))

	require.NoError(t, link.Fill(smockerURL("/products/oxford-shirt")))
	require.NoError(t, fill.Click())
	require.NoError(t, expect.Locator(toasts).ToContainText("Filled brand and price from the link"))
	require.NoError(t, expect.Locator(name).ToHaveValue("Placeholder Shirt"))
	require.NoError(t, expect.Locator(brand).ToHaveValue("Uniqlo"))
	require.NoError(t, expect.Locator(price).ToHaveValue("29.90"))
	require.NoError(t, expect.Locator(page.Locator("#currency")).ToHaveValue("EUR"))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText("Uniqlo"))
	require.NoError(t, expect.Locator(body).ToContainText("29.90"))
}

func smockerURL(path string) string {
	return fmt.Sprintf("%s%s", strings.Replace(smockerAdminURL(), ":9025", ":9024", 1), path)
}

const productPageMocks = `
- request:
    method: GET
    path: /products/oxford-shirt
  response:
    status: 200
    headers:
      Content-Type: text/html; charset=utf-8
    body: >
      <html><head><title>Oxford Shirt | Shop</title>
      <script type="application/ld+json">{"@type":"Product","name":"Oxford Shirt","brand":{"name":"Uniqlo"},"material":"98% cotton, 2% elastane","offers":{"price":"29.90","priceCurrency":"EUR"}}</script>
      </head><body></body></html>
- request:
    method: GET
    path: /products/empty
  response:
    status: 200
    headers:
      Content-Type: text/html
    body: <html><body>Nothing here</body></html>
- request:
    method: GET
    path: /products/missing
  response:
    status: 404
    headers:
      Content-Type: text/html
    body: <html><body>Not found</body></html>
`
