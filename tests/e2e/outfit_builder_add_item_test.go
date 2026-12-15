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

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ Add missing item"}).Click())
	require.NoError(t, expect.Locator(page.GetByText("Pick an item first")).ToBeVisible())

	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName}).Click())
	require.NoError(t, expect.Locator(page.Locator("#draft-status")).ToHaveText("Saved"))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)))

	link := page.GetByLabel("Product link")
	require.NoError(t, link.Fill(smockerURL("/products/oxford-shirt")))
	require.NoError(t, page.Locator("#builder-add-item-forms").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add", Exact: playwright.Bool(true)}).Click())

	pending := page.Locator("#builder-pending-items li")
	require.NoError(t, expect.Locator(pending).ToHaveCount(1))
	require.NoError(t, expect.Locator(link).ToHaveValue(""))

	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2, playwright.LocatorAssertionsToHaveCountOptions{Timeout: playwright.Float(20000)}))
	require.NoError(t, expect.Locator(pending).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#flatlay").GetByRole("img", playwright.LocatorGetByRoleOptions{Name: "Oxford Shirt"})).ToHaveCount(1))

	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))
	wardrobe = page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, expect.Locator(wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Oxford Shirt"})).ToHaveAttribute("aria-pressed", "true"))
}
