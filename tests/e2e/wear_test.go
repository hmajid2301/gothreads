package e2e

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestE2EWear_LogFromItemDetail(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "wear-log@example.com")

	itemName := "Wear Test Shirt"
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)

	wearCount := page.Locator("#wear-count")
	require.NoError(t, expect.Locator(wearCount).ToHaveText("0 times"))

	wearBtn := page.Locator("button:has-text('Wear It Today')")
	require.NoError(t, wearBtn.Click())
	require.NoError(t, expect.Locator(wearCount).ToHaveText("1 time"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged wear #1"))

	require.NoError(t, wearBtn.Click())
	require.NoError(t, expect.Locator(wearCount).ToHaveText("2 times"))

	// Count is persisted, not just swapped in client-side.
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(wearCount).ToHaveText("2 times"))
}
