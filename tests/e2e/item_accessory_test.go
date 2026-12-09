package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AccessoryTypeAndMaterial(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "item-accessory@example.com")
	createItemViaAPI(t, page, "Leather Thing", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Leather Thing')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	accessoryType := page.GetByLabel("Accessory type")
	require.NoError(t, expect.Locator(accessoryType).ToBeHidden(), "only accessories have a subtype")

	_, err = page.Locator("select[name='category']").SelectOption(playwright.SelectOptionValues{Values: &[]string{"Accessories"}})
	require.NoError(t, err)
	require.NoError(t, expect.Locator(accessoryType).ToBeVisible())
	_, err = accessoryType.SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Belt"}})
	require.NoError(t, err)
	require.NoError(t, page.GetByLabel("Material").Fill("Leather"))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText("Belt"))
	require.NoError(t, expect.Locator(body).ToContainText("Leather"))

	// The wardrobe card shows the subtype.
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#wardrobe-grid a[href='%s']", href))).ToContainText("Belt"))
}
