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
	require.NoError(t, expect.Locator(page.Locator("#flatlay").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change Oxford Shirt"})).ToHaveCount(1))
	picked := page.Locator("[data-row] ul[data-picked]")
	require.NoError(t, expect.Locator(picked.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Oxford Shirt"})).ToBeVisible())
	require.NoError(t, expect.Locator(picked.Locator("span.bg-secondary:visible", playwright.LocatorLocatorOptions{HasText: "Just added"})).ToBeVisible())

	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("[data-picker] button[data-name='Oxford Shirt']")).ToHaveAttribute("aria-pressed", "true"))
}

func TestE2EOutfitBuilder_AddMissingToSavedOutfitAndReview(t *testing.T) {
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

	shoes := builderRow(page, "Shoes")
	require.NoError(t, shoes.Locator("button[aria-expanded]").Click())
	require.NoError(t, shoes.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "New from link or photo"}).Click())
	modal := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Add a missing item"})
	require.NoError(t, expect.Locator(modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Shoes", Exact: playwright.Bool(true)})).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, modal.GetByLabel("Product link").Fill(smockerURL("/products/oxford-shirt")))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add to outfit"}).First().Click())

	require.NoError(t, expect.Locator(modal).ToBeHidden())
	review := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Review details"})
	require.NoError(t, expect.Locator(review).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))

	require.NoError(t, review.Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[0-9a-f-]+/edit\?return_to=`)))
	require.NoError(t, expect.Locator(page.GetByText("Editing for outfit")).ToBeVisible())
	_, err := page.Locator("#category").SelectOption(playwright.SelectOptionValues{Values: playwright.StringSlice("Shoes")})
	require.NoError(t, err)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save & back to outfit"}).Click())

	require.NoError(t, page.WaitForURL(editURL))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))
}

func TestE2EOutfitBuilder_ReviewGuardsUnsavedChanges(t *testing.T) {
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

func addMissingFromLink(t *testing.T, page playwright.Page, category, link string) {
	t.Helper()
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Missing something?"}).Click())
	modal := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Add a missing item"})
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: category, Exact: playwright.Bool(true)}).Click())
	require.NoError(t, modal.GetByLabel("Product link").Fill(link))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add to outfit"}).First().Click())
	require.NoError(t, expect.Locator(modal).ToBeHidden())
}
