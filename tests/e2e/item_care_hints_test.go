package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_CareHints(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("item-care-hints@example.com"))
	registerSmockerMocks(t, careTipsMocks)
	createItemViaAPI(t, page, "Suede Loafers", "Shoes")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Suede Loafers')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	openItemEditGroup(t, page, "Materials & care")
	require.NoError(t, page.GetByLabel("Material 1", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Suede"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	care := page.Locator("#care-repairs #item-care")
	require.NoError(t, expect.Locator(care).ToContainText("General care for suede"))
	require.NoError(t, expect.Locator(care).ToContainText("Avoid rain"))

	require.NoError(t, care.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "✨ Get care tips"}).Click())
	require.NoError(t, expect.Locator(care).ToContainText("Care tips for this item"))
	require.NoError(t, expect.Locator(care).ToContainText("Stuff with paper to keep the shape"))
	require.NoError(t, expect.Locator(care.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Refresh AI tips"})).ToBeVisible())

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#care-repairs #item-care")).ToContainText("Stuff with paper to keep the shape"))
}

const careTipsMocks = `
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: garment care assistant
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-care","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant",
      "content":"{\"tips\":[\"Brush with a suede brush once dry\",\"Stuff with paper to keep the shape\"]}"},"finish_reason":"stop"}],
      "usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}
`
