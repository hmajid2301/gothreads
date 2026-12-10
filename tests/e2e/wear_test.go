package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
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

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(wearCount).ToHaveText("2 times"))
}

func TestE2EWear_QuickWearFromWardrobeCard(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("wear-quick-%s@example.com", tag))
	itemName := "Quick Wear Tee " + tag
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	waitForAlpine(t, page)

	wore := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Wore %s today", itemName)})
	require.NoError(t, wore.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged wear #1"))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#wardrobe-grid > div:has-text('%s')", itemName))).ToContainText("1/5"))
	require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/wardrobe", webappURL)))

	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("1 time"))
}

func TestE2EWear_RemoveFromHistory(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "wear-remove@example.com")

	itemName := "Wear Remove " + uuid.Must(uuid.NewV7()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)

	history := page.Locator("section[aria-label='Wear history']")
	require.NoError(t, expect.Locator(history).ToContainText("Not worn yet"))

	require.NoError(t, page.Locator("button:has-text('Wear It Today')").Click())
	wearCount := page.Locator("#wear-count")
	require.NoError(t, expect.Locator(wearCount).ToHaveText("1 time"))
	removeBtn := history.Locator("button:has-text('Remove')")
	require.NoError(t, expect.Locator(removeBtn).ToHaveCount(1))

	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	require.NoError(t, removeBtn.Click())

	require.NoError(t, expect.Locator(wearCount).ToHaveText("0 times"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Wear removed"))
	require.NoError(t, expect.Locator(history).ToContainText("Not worn yet"))
}
