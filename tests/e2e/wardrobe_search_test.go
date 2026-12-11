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

func TestE2EWardrobe_MobileFilterSheet(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-sheet-%s@example.com", tag))
	require.NoError(t, page.SetViewportSize(390, 844))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Sheet Tee", Category: "Tops", Brand: "Uniqlo"})
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Sheet Jeans", Category: "Bottoms", Brand: "H&M"})

	require.NoError(t, page.AddInitScript(playwright.Script{Content: playwright.String("localStorage.removeItem('wardrobeInsightsOpen')")}))
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	waitForAlpine(t, page)

	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	brand := page.Locator("select[name='brand']")
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-insights")).ToBeHidden())
	require.NoError(t, expect.Locator(brand).ToBeHidden())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open filters"}).Click())
	require.NoError(t, expect.Locator(brand).ToBeVisible())
	_, err := brand.SelectOption(playwright.SelectOptionValues{Values: &[]string{"H&M"}})
	require.NoError(t, err)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Done"}).Click())

	require.NoError(t, page.WaitForURL("**/wardrobe?*brand=H%26M*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator("#filters-count")).ToHaveText("Filters (1)"))
	chip := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Brand: H&M"})
	require.NoError(t, expect.Locator(chip).ToBeVisible())

	require.NoError(t, chip.Click())
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("#active-filters a[aria-label^='Remove filter:']")).ToHaveCount(0))

	fits, err := page.Evaluate("() => document.documentElement.scrollWidth <= window.innerWidth")
	require.NoError(t, err)
	require.Equal(t, true, fits)
}
