package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitBuilder_AddMissingItemFromLink(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("builder-add-item-%d@example.com", time.Now().UnixNano()))
	registerSmockerMocks(t, productPageMocks)
	suffix := time.Now().Format("150405.000")
	jeansName := fmt.Sprintf("Builder Jeans %s", suffix)
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Missing something?"}).Click())
	modal := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Add a missing item"})
	require.NoError(t, expect.Locator(modal.GetByText("Pick an item first")).ToBeVisible())
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close"}).Click())

	pickBuilderItem(t, page, "Bottoms", jeansName)
	require.NoError(t, expect.Locator(page.Locator("#draft-status")).ToHaveText("Saved"))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)))

	addMissingFromLink(t, page, "Tops", smockerURL("/products/oxford-shirt"))

	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2, playwright.LocatorAssertionsToHaveCountOptions{Timeout: playwright.Float(20000)}))
	tops := builderSlot(page, "Tops")
	require.NoError(t, expect.Locator(tops.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change Oxford Shirt"})).ToHaveCount(1))
	require.NoError(t, expect.Locator(tops.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Oxford Shirt"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#builder-notes span.bg-secondary:visible", playwright.PageLocatorOptions{HasText: "Just added"})).ToBeVisible())

	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))
	require.NoError(t, expect.Locator(builderSlot(page, "Tops")).ToContainText("Oxford Shirt"))
}

func TestE2EOutfitBuilder_AddMissingToSavedOutfitAndReview(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("builder-add-saved-%d@example.com", time.Now().UnixNano()))
	registerSmockerMocks(t, productPageMocks)
	suffix := time.Now().Format("150405.000")
	jeansName := fmt.Sprintf("Saved Jeans %s", suffix)
	outfitName := fmt.Sprintf("Market Run %s", suffix)
	createItemViaAPI(t, page, jeansName, "Bottoms")
	createOutfitViaUI(t, page, outfitName, jeansName)
	openOutfit(t, page, outfitName)
	editURL := regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)
	gotoAndWait(t, page, page.URL()+"/edit")
	waitForAlpine(t, page)

	openBuilderSlot(t, page, "Shoes")
	require.NoError(t, builderPicker(page, "Shoes").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "New from link or photo"}).Click())
	modal := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Add a missing item"})
	require.NoError(t, expect.Locator(modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Shoes", Exact: playwright.Bool(true)})).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, modal.GetByLabel("Product link").Fill(smockerURL("/products/oxford-shirt")))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add to outfit"}).First().Click())

	require.NoError(t, expect.Locator(modal).ToBeHidden())
	require.NoError(t, expect.Locator(builderSlot(page, "Shoes")).ToContainText("Oxford Shirt", playwright.LocatorAssertionsToContainTextOptions{Timeout: playwright.Float(20000)}))
	review := page.Locator("#builder-notes").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Review details"})
	require.NoError(t, expect.Locator(review).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))

	require.NoError(t, review.Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[0-9a-f-]+/edit\?return_to=`)))
	require.NoError(t, expect.Locator(page.GetByText("Editing for outfit")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("input[name='category'][value='Shoes']")).ToBeChecked())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save & back to outfit"}).Click())

	require.NoError(t, page.WaitForURL(editURL))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))
}

func TestE2EOutfitBuilder_ReviewGuardsUnsavedChanges(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("builder-guard-%d@example.com", time.Now().UnixNano()))
	registerSmockerMocks(t, productPageMocks)
	suffix := time.Now().Format("150405.000")
	jeansName := fmt.Sprintf("Guard Jeans %s", suffix)
	outfitName := fmt.Sprintf("Guarded %s", suffix)
	createItemViaAPI(t, page, jeansName, "Bottoms")
	createOutfitViaUI(t, page, outfitName, jeansName)
	openOutfit(t, page, outfitName)
	gotoAndWait(t, page, page.URL()+"/edit")
	waitForAlpine(t, page)

	addMissingFromLink(t, page, "Tops", smockerURL("/products/oxford-shirt"))
	review := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Review details"})
	require.NoError(t, expect.Locator(review).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))

	require.NoError(t, page.Locator("#outfit-name").Fill(outfitName+" renamed"))
	require.NoError(t, review.Click())

	guard := page.GetByRole("alertdialog", playwright.PageGetByRoleOptions{Name: "Save your outfit changes first?"})
	require.NoError(t, expect.Locator(guard).ToBeVisible())
	require.NoError(t, guard.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save & go"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[0-9a-f-]+/edit\?return_to=`)))
}

func TestE2EOutfitBuilder_SuggestOneFillsTheRow(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("builder-suggest-one-%d@example.com", time.Now().UnixNano()))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Suggest Tee %s", suffix)
	bootsName := fmt.Sprintf("Suggest Boots %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, bootsName, "Shoes")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)
	pickBuilderItem(t, page, "Tops", teeName)

	openBuilderSlot(t, page, "Shoes")
	bootsID, err := builderPickerItem(page, "Shoes", bootsName).GetAttribute("data-id")
	require.NoError(t, err)
	openBuilderDetails(t, page)
	require.NoError(t, page.GetByLabel("What are you dressing for? (optional)").Fill("Pick practical boots for rain"))
	registerSmockerMocks(t, fmt.Sprintf(`
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Pick practical boots for rain
  response:
    status: 200
    delay: 2s
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-one","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"name\":\"Easy\",\"description\":\"\",\"reasoning\":\"\",\"items\":[{\"id\":\"%s\",\"name\":\"%s\",\"category\":\"Shoes\",\"reason\":\"Grounds the tee\"}]}"},"finish_reason":"stop"}]}
`, bootsID, bootsName))

	require.NoError(t, builderPicker(page, "Shoes").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Suggest one", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.GetByText("Thinking…")).ToBeVisible())

	shoes := builderSlot(page, "Shoes")
	require.NoError(t, expect.Locator(shoes.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove " + bootsName})).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))
	require.NoError(t, expect.Locator(page.Locator("#builder-notes").GetByText("✨ AI pick")).ToBeVisible())
	require.NoError(t, expect.Locator(builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove " + teeName})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByText("AI added 1 item")).ToBeVisible())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(shoes.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove " + bootsName})).ToHaveCount(0))
	require.NoError(t, expect.Locator(builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove " + teeName})).ToBeVisible())
}

func addMissingFromLink(t *testing.T, page playwright.Page, category, link string) {
	t.Helper()
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Missing something?"}).Click())
	modal := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Add a missing item"})
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: category, Exact: playwright.Bool(true)}).Click())
	require.NoError(t, modal.GetByLabel("Product link").Fill(link))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add to outfit"}).First().Click())
	require.NoError(t, expect.Locator(modal).ToBeHidden())
}
