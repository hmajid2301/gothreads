package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECalendar_LoggingTodayAddsAndKeepsMain(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-append@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 900))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	first, second := "Commute Layers "+suffix, "Gym Kit "+suffix
	createItemViaAPI(t, page, "Commute Shirt "+suffix, "Tops")
	createItemViaAPI(t, page, "Gym Shorts "+suffix, "Bottoms")
	createOutfitViaUI(t, page, first, "Commute Shirt "+suffix)
	createOutfitViaUI(t, page, second, "Gym Shorts "+suffix)

	wearTodayFromOutfitPage(t, page, first)
	wearTodayFromOutfitPage(t, page, second)

	today := time.Now().UTC()
	cell := openCalendarDay(t, page, today)
	entries := dayEntries(dayPanel(page))
	require.NoError(t, expect.Locator(entries).ToHaveCount(2))
	require.NoError(t, expect.Locator(entries.First()).ToContainText(first))
	require.NoError(t, expect.Locator(dayPanel(page).Locator("[data-main-entry]")).ToContainText(first))
	require.NoError(t, expect.Locator(entries.Nth(1)).ToContainText(second))
	preview := cell.Locator("[data-week-outfit]")
	require.NoError(t, expect.Locator(preview).ToContainText(first))
	require.NoError(t, expect.Locator(preview).Not().ToContainText(second))
	require.NoError(t, expect.Locator(preview.Locator("[data-more-outfits]")).ToHaveText("+1"))

	makeMain := entries.Nth(1).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Make %s the main outfit", second)})
	require.NoError(t, makeMain.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Main outfit changed"))
	require.NoError(t, expect.Locator(entries.First()).ToContainText(second))
	require.NoError(t, expect.Locator(dayPanel(page).Locator("[data-main-entry]")).ToContainText(second))
	require.NoError(t, expect.Locator(preview).ToContainText(second))
	require.NoError(t, expect.Locator(preview).Not().ToContainText(first))
	require.NoError(t, expect.Locator(preview.Locator("[data-more-outfits]")).ToHaveText("+1"))

	_, err := page.Reload()
	require.NoError(t, err)
	require.NoError(t, expect.Locator(calendarCell(page, today)).ToContainText(second))
}

func wearTodayFromOutfitPage(t *testing.T, page playwright.Page, outfitName string) {
	t.Helper()

	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)

	wear := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})
	resp, err := page.ExpectResponse("**/calendar/days/*", func() error { return wear.Click() })
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", outfitName)))
}
