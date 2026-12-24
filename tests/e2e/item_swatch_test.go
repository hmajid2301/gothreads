package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemColourSwatch(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-swatch@example.com"))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Swatch Oxford", Category: "Tops", Color: "Navy blue"})
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Swatch Chinos", Category: "Bottoms", Color: "Stone"})

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open filters"}).Click())
	require.NoError(t, expect.Locator(page.Locator("input[name='swatch'][value='Stripes']")).ToHaveCount(0), "only swatches in use are offered")
	require.NoError(t, page.Locator("#wardrobe-filters label").Filter(playwright.LocatorFilterOptions{Has: page.Locator("input[name='swatch'][value='Navy']")}).Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?*swatch=Navy*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Swatch Oxford"))

	href, err := cards.First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("radio", playwright.PageGetByRoleOptions{Name: "Navy", Exact: playwright.Bool(true)})).ToBeChecked())

	require.NoError(t, page.Locator("label[title='Stripes']").Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?swatch=Stripes", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Swatch Oxford"))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Colour: Stripes"})).ToBeVisible())

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?swatch=Navy", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(0))
}
