package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECalendar_SwapItemForADay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "calendar-swap@example.com")

	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	jeans := "Swap Jeans " + suffix
	chinos := "Swap Chinos " + suffix
	outfitName := "Swap Fit " + suffix
	createItemViaAPI(t, page, jeans, "Bottoms")
	createItemViaAPI(t, page, chinos, "Bottoms")
	createOutfitViaUI(t, page, outfitName, jeans)

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 12, 0, 0, 0, 0, time.UTC)
	cellID := fmt.Sprintf("#day-%s", day.Format(time.DateOnly))
	calendarURL := fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01"))
	gotoAndWait(t, page, calendarURL)
	waitForAlpine(t, page)

	require.NoError(t, page.Locator(cellID+" button").Click())
	editor := page.Locator("#day-editor")
	_, err := editor.Locator("select[name='outfit_id']").SelectOption(playwright.SelectOptionValues{Labels: &[]string{outfitName}})
	require.NoError(t, err)
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", outfitName)))

	require.NoError(t, page.Locator(cellID+" button").Click())
	swap := editor.GetByLabel("Swap " + jeans)
	require.NoError(t, expect.Locator(swap).ToBeVisible())
	_, err = swap.SelectOption(playwright.SelectOptionValues{Labels: &[]string{chinos}})
	require.NoError(t, err)
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save swaps"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Swapped for this day"))
	require.NoError(t, expect.Locator(page.Locator(cellID)).ToContainText("swapped"))

	assertItemWears(t, page, chinos, "1 time")
	assertItemWears(t, page, jeans, "0 times")

	gotoAndWait(t, page, calendarURL)
	waitForAlpine(t, page)
	require.NoError(t, page.Locator(cellID+" button").Click())
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Reset to outfit"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Back to "+outfitName))
	require.NoError(t, expect.Locator(page.Locator(cellID)).Not().ToContainText("swapped"))

	assertItemWears(t, page, jeans, "1 time")
	assertItemWears(t, page, chinos, "0 times")
}

func assertItemWears(t *testing.T, page playwright.Page, itemName, want string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText(want))
}
