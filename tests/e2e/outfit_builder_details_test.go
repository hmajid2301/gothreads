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

func TestE2EOutfitBuilderDetailsAndFinishWithAI(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("builder-finish-ai@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Finish Oxford %s", suffix)
	bootsName := fmt.Sprintf("Finish Chelsea Boots %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, bootsName, "Shoes")
	teeID := strings.TrimPrefix(itemHref(t, page, teeName), "/items/")
	bootsID := strings.TrimPrefix(itemHref(t, page, bootsName), "/items/")
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new?items=%s,%s", webappURL, teeID, bootsID))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#outfit-name").Fill("Original Dinner Look"))
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	originalURL := page.URL()

	require.NoError(t, page.SetViewportSize(390, 844))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	field := page.Locator("[data-name-field]")
	name := page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	suggest := field.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Suggest a name"})
	require.NoError(t, expect.Locator(suggest).ToBeVisible())
	fieldBox, err := field.BoundingBox()
	require.NoError(t, err)
	nameBox, err := name.BoundingBox()
	require.NoError(t, err)
	suggestBox, err := suggest.BoundingBox()
	require.NoError(t, err)
	require.LessOrEqual(t, nameBox.X+nameBox.Width, suggestBox.X, "Suggest sits beside the name, not over it")
	require.LessOrEqual(t, suggestBox.X+suggestBox.Width, fieldBox.X+fieldBox.Width, "Suggest stays inside the field group")

	details := page.Locator("details[data-builder-details]")
	brief := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "What are you dressing for? (optional)", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(details).Not().ToHaveAttribute("open", ""))
	require.NoError(t, expect.Locator(brief).ToBeHidden(), "occasion folds into Details")

	openBuilderSlot(t, page, "Tops")
	require.Equal(t, "hidden", rootOverflow(t, page), "the page behind the sheet does not scroll")
	require.NoError(t, builderPickerItem(page, "Tops", teeName).Click())
	require.NoError(t, expect.Locator(page.Locator("#builder-picker")).ToBeHidden())
	require.NotEqual(t, "hidden", rootOverflow(t, page))

	openBuilderDetails(t, page)
	occasion := fmt.Sprintf("Dinner after work %s", suffix)
	require.NoError(t, brief.Fill(occasion))
	registerSmockerMocks(t, fmt.Sprintf(`
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: %s
  response:
    status: 200
    delay: 1s
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-finish","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"name\":\"After Hours\",\"description\":\"\",\"reasoning\":\"\",\"items\":[{\"id\":\"%s\",\"name\":\"%s\",\"category\":\"Tops\",\"reason\":\"\"},{\"id\":\"%s\",\"name\":\"%s\",\"category\":\"Shoes\",\"reason\":\"Smart enough for dinner\"}]}"},"finish_reason":"stop"}]}
`, occasion, teeID, teeName, bootsID, bootsName))

	finish := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Finish with AI", Exact: playwright.Bool(true)})
	require.NoError(t, finish.Click())
	require.NoError(t, expect.Locator(page.GetByText("Thinking…")).ToBeVisible())
	shoes := builderSlot(page, "Shoes")
	require.NoError(t, expect.Locator(shoes.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove " + bootsName})).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))
	require.NoError(t, expect.Locator(page.GetByText("AI added 1 item")).ToBeVisible())
	require.NoError(t, expect.Locator(finish).ToBeVisible())
	require.NoError(t, expect.Locator(name).ToHaveValue("After Hours"))

	require.NoError(t, expect.Locator(page.Locator("#builder-reuse-notice")).ToContainText("Original Dinner Look"))
	require.NoError(t, page.Locator("#builder-submit-mobile").Click())
	require.NoError(t, page.WaitForURL(originalURL))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(bootsName))
}

func rootOverflow(t *testing.T, page playwright.Page) string {
	t.Helper()
	v, err := page.Evaluate("() => getComputedStyle(document.documentElement).overflow")
	require.NoError(t, err)
	s, _ := v.(string)
	return s
}
