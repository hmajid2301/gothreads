package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_CareAndAcquired(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-care@example.com"))
	createItemViaAPI(t, page, "Wool Jumper", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Wool Jumper')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	openItemEditGroup(t, page, "Size, price & shop link")
	require.NoError(t, page.Locator("#acquired_on").Fill("2024-03-15"))
	openItemEditGroup(t, page, "Materials & care")
	require.NoError(t, page.Locator("#washing_details").Fill("Hand wash cold\nDry flat"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	require.NoError(t, expect.Locator(page.Locator("#care-repairs #item-care")).ToContainText("Dry flat"))

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	openItemEditGroup(t, page, "Size, price & shop link")
	require.NoError(t, expect.Locator(page.Locator("#acquired_on")).ToHaveValue("2024-03-15"))
}
