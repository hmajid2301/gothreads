package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemOuterwear_Type(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-outerwear@example.com"))
	createItemViaAPI(t, page, "Waxed Thing", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Waxed Thing')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	outerwearType := page.GetByLabel("Outerwear type")
	require.NoError(t, expect.Locator(outerwearType).ToBeHidden(), "only outerwear has an outerwear type")

	pickItemCategory(t, page, "Outerwear")
	require.NoError(t, expect.Locator(outerwearType).ToBeVisible())
	openItemEditGroup(t, page, "Laundry & layering")
	outdoor := page.GetByLabel("Outdoor layer — taken off indoors")
	require.NoError(t, expect.Locator(outdoor).Not().ToBeChecked())

	_, err = outerwearType.SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Raincoat"}})
	require.NoError(t, err)
	require.NoError(t, expect.Locator(outdoor).ToBeChecked(), "raincoats are an outdoor layer by default")

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Outerwear"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#wardrobe-grid a[href='%s']", href))).ToContainText("Raincoat"))

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(outerwearType).ToHaveValue("Raincoat"))
	pickItemCategory(t, page, "Tops")
	require.NoError(t, expect.Locator(outerwearType).ToBeHidden())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#wardrobe-grid a[href='%s']", href))).Not().ToContainText("Raincoat"), "type is cleared when leaving outerwear")
}
