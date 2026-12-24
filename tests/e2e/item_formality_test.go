package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemFormality_EditAndFilter(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-formality-edit@example.com"))
	createItemViaAPI(t, page, "Formality Check Blazer", "Outerwear")
	createItemViaAPI(t, page, "Formality Tee", "Tops")
	href := itemHref(t, page, "Formality Check Blazer")
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#formality-picker label:has(input[value='smart'])").Click())
	_, err := page.GetByLabel("Outerwear type").SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Suit"}})
	require.NoError(t, err)
	require.NoError(t, expect.Locator(page.GetByText("Counts as your bottoms in outfits")).ToBeVisible())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Suit · Smart"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?formality=smart", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Formality Check Blazer"))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Formality: Smart"})).ToBeVisible())

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?formality=none", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Formality Tee"))
}

func TestE2EItemFormality_Suggest(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-formality-suggest@example.com"))
	registerSmockerMocks(t, formalityMocks)
	createItemViaAPI(t, page, "Suggest Linen Suit", "Outerwear")
	href := itemHref(t, page, "Suggest Linen Suit")

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	picker := page.Locator("#formality-picker")
	require.NoError(t, picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Suggest"}).Click())
	require.NoError(t, expect.Locator(picker).ToContainText("Suggested by AI"))
	require.NoError(t, expect.Locator(picker.Locator("input[name='formality'][value='smart']")).ToBeChecked())

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText("· Smart"), "suggesting never saves")
}

func TestE2EItemFormality_Bulk(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-formality-bulk@example.com"))
	createItemViaAPI(t, page, "Bulk Formal Tee", "Tops")
	createItemViaAPI(t, page, "Bulk Formal Shorts", "Bottoms")
	btn := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, btn("Select").Click())
	require.NoError(t, btn("Select all shown").Click())
	require.NoError(t, btn("Formality…").Click())
	require.NoError(t, page.Locator("#bulk-items label:has(input[name='formality'][value='casual'])").Click())
	require.NoError(t, btn("Set formality").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Set formality on 2 items"))

	gotoAndWait(t, page, webappURL+"/wardrobe?formality=casual")
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid a[href*='/items/']")).ToHaveCount(2))
}

func TestE2EItemFormality_Review(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-formality-review@example.com"))
	registerSmockerMocks(t, formalityMocks)
	createItemViaAPI(t, page, "Review Wool Suit", "Outerwear")
	createItemViaAPI(t, page, "Review Tee", "Tops")
	createItemViaAPI(t, page, "Review Scarf", "Accessories")
	createItemViaAPI(t, page, "Review Coat", "Outerwear")
	coatHref := itemHref(t, page, "Review Coat")
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")

	gotoAndWait(t, page, webappURL+"/wardrobe")
	nudge := page.Locator("#formality-nudge")
	require.NoError(t, expect.Locator(nudge).ToContainText("4 items have no formality yet."))
	require.NoError(t, nudge.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Suggest with AI"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/items/formality"))
	waitForAlpine(t, page)

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "✨ Suggest with AI"}).Click())
	review := page.Locator("#formality-review")
	require.NoError(t, expect.Locator(review).ToContainText("Review 4 suggestions", playwright.LocatorAssertionsToContainTextOptions{Timeout: playwright.Float(30000)}))
	require.NoError(t, expect.Locator(review).ToContainText("AI wasn't sure about these"))

	status, err := page.Evaluate(fmt.Sprintf(`async () => (await fetch(%q, {
		method: 'PUT', headers: {'Content-Type': 'application/json'},
		body: JSON.stringify({name: 'Review Coat', category: 'Outerwear', formality: 'formal'}),
	})).status`, webappURL+coatHref))
	require.NoError(t, err)
	require.EqualValues(t, 200, status)

	teeRow := review.Locator("li", playwright.LocatorLocatorOptions{HasText: "Review Tee"})
	require.NoError(t, teeRow.Locator("label:has(input[value='smart_casual'])").Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Saved formality for 2 items"))

	for _, tt := range []struct{ filter, name string }{
		{"smart", "Review Wool Suit"},
		{"smart_casual", "Review Tee"},
		{"formal", "Review Coat"},
		{"none", "Review Scarf"},
	} {
		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?formality=%s", webappURL, tt.filter))
		require.NoError(t, expect.Locator(cards).ToHaveCount(1), tt.filter)
		require.NoError(t, expect.Locator(cards.First()).ToContainText(tt.name), tt.filter)
	}

	gotoAndWait(t, page, webappURL+"/items/formality")
	require.NoError(t, expect.Locator(page.Locator("#formality-review")).ToContainText("Every item has a formality, or you've reviewed it."))
	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, expect.Locator(page.Locator("#formality-nudge")).ToHaveCount(0))
}

// Suits are smart, tees and coats casual; anything else is left out so it lands under "AI wasn't sure".
const formalityMocks = `
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Rate how dressy each clothing item
  dynamic_response:
    engine: lua
    script: >
      local rows = {}
      for id, name in string.gmatch(request.body.messages[2].content, '%- id ([%w%-]+): "([^"]*)"') do
        local level = nil
        if name:find("Suit") then level = "smart" elseif name:find("Tee") or name:find("Coat") then level = "casual" end
        if level then table.insert(rows, '{\\"id\\":\\"' .. id .. '\\",\\"formality\\":\\"' .. level .. '\\"}') end
      end
      return {
        status = 200,
        headers = { ["Content-Type"] = "application/json" },
        body = '{"id":"chatcmpl-formality","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\\"items\\":[' .. table.concat(rows, ",") .. ']}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}'
      }
`
