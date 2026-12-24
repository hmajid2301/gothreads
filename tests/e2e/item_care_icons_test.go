package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemCareIconsFromAI(t *testing.T) {
	t.Parallel()

	registerSmockerMocks(t, `
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Turn these care notes into care instructions
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-care-icons","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"care_instructions\":[{\"kind\":\"machine_wash\",\"text\":\"Machine wash at max 30°C\",\"max_temp_c\":30},{\"kind\":\"do_not_tumble_dry\",\"text\":\"Do not tumble dry\"}]}"},"finish_reason":"stop"}]}
`)

	page := setupTestWithLogin(t, uniqueEmail("item-care-icons@example.com"))
	createItemViaAPI(t, page, "Care Icon Crew", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Care Icon Crew')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	openItemEditGroup(t, page, "Materials & care")

	fill := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fill care icons with AI"})
	require.NoError(t, expect.Locator(fill).ToBeDisabled(), "nothing to read yet")

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Add care instruction"}).Click())
	require.NoError(t, page.GetByLabel("Care wording").Fill("Dry clean"))
	require.NoError(t, page.Locator("#washing_details").Fill("Machine wash at max 30°C. Do not tumble dry."))
	require.NoError(t, expect.Locator(fill).ToBeEnabled())

	require.NoError(t, fill.Click())
	care := page.Locator("#care-field")
	require.NoError(t, expect.Locator(care).ToContainText("Filled from your care notes"))
	wording := care.GetByLabel("Care wording")
	require.NoError(t, expect.Locator(wording).ToHaveCount(2))
	require.NoError(t, expect.Locator(wording.First()).ToHaveValue("Machine wash at max 30°C"))

	require.NoError(t, care.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(wording).ToHaveCount(1))
	require.NoError(t, expect.Locator(wording.First()).ToHaveValue("Dry clean"))

	require.NoError(t, fill.Click())
	require.NoError(t, expect.Locator(wording).ToHaveCount(2))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	require.NoError(t, expect.Locator(page.Locator("#item-care")).ToContainText("Do not tumble dry"))
	require.NoError(t, expect.Locator(page.Locator("#item-care")).Not().ToContainText("Dry clean"))
}
