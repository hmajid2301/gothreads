package e2e

import (
	"fmt"
	"os"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AddFromLink(t *testing.T) {
	page := setupTestWithLogin(t, "item-from-link@example.com")
	registerSmockerMocks(t, productPageMocks)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/from-link", webappURL))
	waitForAlpine(t, page)

	links := smockerURL("/products/oxford-shirt") + "\n" + smockerURL("/products/missing")
	require.NoError(t, page.Locator(`textarea[name="urls"]`).Fill(links))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())

	queue := page.Locator("#import-queue")
	failed := queue.Locator("article", playwright.LocatorLocatorOptions{HasText: "Couldn't read that page"})
	require.NoError(t, expect.Locator(failed).ToBeVisible())
	require.NoError(t, expect.Locator(failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Retry"})).ToBeVisible())

	name := queue.Locator(`input[name="name"]`)
	require.NoError(t, expect.Locator(name).ToHaveValue("Oxford Shirt"))
	require.NoError(t, expect.Locator(queue.Locator(`input[name="brand"]`)).ToHaveValue("Uniqlo"))
	require.NoError(t, expect.Locator(queue.Locator(`input[name="price"]`)).ToHaveValue("29.90"))
	for i, want := range []struct{ name, percent string }{{"Cotton", "98"}, {"Elastane", "2"}} {
		require.NoError(t, expect.Locator(queue.Locator(`input[name="material_name"]`).Nth(i)).ToHaveValue(want.name))
		require.NoError(t, expect.Locator(queue.Locator(`input[name="material_percent"]`).Nth(i)).ToHaveValue(want.percent))
	}

	require.NoError(t, failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove"}).Click())
	require.NoError(t, expect.Locator(failed).ToHaveCount(0))

	_, err := queue.Locator(`select[name="category"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"Bottoms"}})
	require.NoError(t, err)

	require.NoError(t, queue.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add item"}).Click())
	require.NoError(t, expect.Locator(queue).ToContainText("Item Added"))
	require.NoError(t, expect.Locator(queue).ToContainText("Oxford Shirt"))
}

func TestE2EItem_AddFromLinkBlockedPage(t *testing.T) {
	page := setupTestWithLogin(t, "item-from-link-blocked@example.com")
	registerSmockerMocks(t, blockedProductPageMocks)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/from-link", webappURL))
	waitForAlpine(t, page)

	links := smockerURL("/products/alno") + "\n" + smockerURL("/products/walled")
	require.NoError(t, page.Locator(`textarea[name="urls"]`).Fill(links))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())

	queue := page.Locator("#import-queue")
	require.NoError(t, expect.Locator(queue.Locator(`input[name="name"]`)).ToHaveValue("Alnö Monochrome II"))
	require.NoError(t, expect.Locator(queue.Locator(`input[name="brand"]`)).ToHaveValue("Myrqvist"))

	failed := queue.Locator("article", playwright.LocatorLocatorOptions{HasText: "Couldn't read that page"})
	require.NoError(t, failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Paste page source"}).Click())
	require.NoError(t, failed.Locator(`textarea[name="page_html"]`).Fill(
		`<html><head><script type="application/ld+json">{"@type":"Product","name":"Walled Jacket","brand":"Fortress","category":"Outerwear"}</script></head></html>`,
	))
	require.NoError(t, failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Read pasted page"}).Click())

	require.NoError(t, expect.Locator(queue.Locator(`input[name="name"]`).Nth(1)).ToHaveValue("Walled Jacket"))
	require.NoError(t, expect.Locator(queue.Locator(`input[name="brand"]`).Nth(1)).ToHaveValue("Fortress"))
}

func TestE2EItem_AddFromLinkWithOwnPhoto(t *testing.T) {
	page := setupTestWithLogin(t, "item-from-link-own-photo@example.com")
	registerSmockerMocks(t, productPageMocks)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/from-link", webappURL))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator(`textarea[name="urls"]`).Fill(smockerURL("/products/oxford-shirt")))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())

	queue := page.Locator("#import-queue")
	require.NoError(t, expect.Locator(queue.Locator(`input[name="name"]`)).ToHaveValue("Oxford Shirt"))
	require.NoError(t, expect.Locator(queue.GetByText("Upload your own")).ToBeVisible())

	webp, err := os.ReadFile(testdataPath("..", "internal", "transport", "http", "handlers", "testdata", "photo.webp"))
	require.NoError(t, err)
	require.NoError(t, queue.GetByLabel("Upload your own photo").SetInputFiles([]playwright.InputFile{
		{Name: "mine.webp", MimeType: "image/webp", Buffer: webp},
	}))

	_, err = queue.Locator(`select[name="category"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"Tops"}})
	require.NoError(t, err)
	require.NoError(t, queue.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add item"}).Click())
	require.NoError(t, expect.Locator(queue).ToContainText("Item Added"))

	href, err := queue.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "View item"}).GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	src, err := page.Locator(`img[src^="/images/items/"]`).First().GetAttribute("src")
	require.NoError(t, err)
	resp, err := page.Request().Get(webappURL + src)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.Equal(t, "image/png", resp.Headers()["content-type"])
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
