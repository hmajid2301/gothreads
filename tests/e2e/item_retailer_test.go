package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemRetailer_EditShowsOnItemPage(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-retailer@example.com"))
	createItemViaAPI(t, page, "Retailer Overshirt", "Tops")
	href := itemHref(t, page, "Retailer Overshirt")

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	openItemEditGroup(t, page, "Size, price & shop link")
	require.NoError(t, page.Locator("#retailer").Fill("Selfridges"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	require.NoError(t, expect.Locator(page.Locator("#item-retailer")).ToContainText("Bought at Selfridges"))

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	require.NoError(t, expect.Locator(page.Locator("#retailer")).ToHaveValue("Selfridges"))
	require.NoError(t, expect.Locator(page.Locator("#retailers option[value='Selfridges']")).ToHaveCount(1))
}
