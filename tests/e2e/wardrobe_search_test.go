package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobe_SearchAndFilter(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-search-%s@example.com", tag))
	createItemViaAPI(t, page, "Zephyr running tee", "Tops")
	createItemViaAPI(t, page, "Zephyr cargo trousers", "Bottoms")
	createItemViaAPI(t, page, "Plain hoodie", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	count := page.Locator("#wardrobe-count")
	require.NoError(t, expect.Locator(cards).ToHaveCount(3))

	require.NoError(t, page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search wardrobe"}).Fill("zeph"))
	require.NoError(t, page.WaitForURL("**/wardrobe?q=zeph*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(count).ToHaveText("2 items"))

	require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Bottoms')").Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?q=zeph&category=Bottoms*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Zephyr cargo trousers"))
	require.NoError(t, expect.Locator(count).ToHaveText("1 item"))

	require.NoError(t, page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search wardrobe"}).Fill("hoodie"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-results")).ToContainText("No matches"))

	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?q=hoodie", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Clear filters"}).First().Click())
	require.NoError(t, expect.Locator(cards).ToHaveCount(3))
}
