package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemPattern_EditAndFilter(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-pattern-edit@example.com"))
	createItemViaAPI(t, page, "Plain Tee", "Tops")
	createItemViaAPI(t, page, "Solid Tee", "Tops")
	href := itemHref(t, page, "Plain Tee")
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#pattern-picker label:has(input[value='check'])").Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#pattern-picker input[name='pattern'][value='check']")).ToBeChecked())

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?pattern=check", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Plain Tee"))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Pattern: Check"})).ToBeVisible())

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?pattern=none", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Solid Tee"))
}

func TestE2EItemPattern_Suggest(t *testing.T) {
	t.Parallel()

	registerSmockerMocks(t, patternSuggestMocks)
	page := setupTestWithLogin(t, uniqueEmail("item-pattern-suggest@example.com"))
	createItemViaAPI(t, page, "Suggest Pattern Shirt", "Tops")
	href := itemHref(t, page, "Suggest Pattern Shirt")

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#item-photo ~ form input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "cover.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(page.Locator("#item-photo img").First()).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))

	picker := page.Locator("#pattern-picker")
	require.NoError(t, picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Suggest"}).Click())
	require.NoError(t, expect.Locator(picker).ToContainText("Suggested by AI"))
	require.NoError(t, expect.Locator(picker.Locator("input[name='pattern'][value='check']")).ToBeChecked())

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText("Check"), "suggesting never saves")
}

func TestE2EItemPattern_Bulk(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-pattern-bulk@example.com"))
	createItemViaAPI(t, page, "Bulk Tee", "Tops")
	createItemViaAPI(t, page, "Bulk Shorts", "Bottoms")
	btn := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, btn("Select").Click())
	require.NoError(t, btn("Select all shown").Click())
	require.NoError(t, btn("Pattern…").Click())
	require.NoError(t, page.Locator("#bulk-items label:has(input[name='pattern'][value='stripes'])").Click())
	require.NoError(t, btn("Set pattern").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Set pattern on 2 items"))

	gotoAndWait(t, page, webappURL+"/wardrobe?pattern=stripes")
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid a[href*='/items/']")).ToHaveCount(2))
}

func TestE2EItemPattern_PreviewCard(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-pattern-preview@example.com"))
	createItemViaAPI(t, page, "Check Shirt", "Tops")

	result, err := page.Evaluate(fmt.Sprintf(`async () => {
		const items = await (await fetch('%s/items')).json();
		const target = items.find(i => i.name === 'Check Shirt');
		const resp = await fetch('%s/outfits', {
			method: 'POST',
			body: new URLSearchParams({ name: 'Check Outfit', item_ids: target.id })
		});
		return resp.status;
	}`, webappURL, webappURL))
	require.NoError(t, err)
	require.InDelta(t, 200, result, 0)

	gotoAndWait(t, page, webappURL+"/outfits")
	require.NoError(t, expect.Locator(page.Locator(".pattern-check-soft")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator(".pattern-check")).ToBeVisible())
}

const patternSuggestMocks = `
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Pick the main fabric pattern
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-pattern","object":"chat.completion","model":"test-vision","choices":[{"index":0,"message":{"role":"assistant","content":"{\"pattern\":\"check\"}"},"finish_reason":"stop"}]}
`
