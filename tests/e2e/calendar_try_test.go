package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECalendar_TryOnTheBoardPlansAndUndoes(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-try@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Tee and Jeans", "white-tee", "dark-jeans", "boots")
	seedOutfitWithItems(t, email, "Spare Denim", "grey-tee", "levis")

	today := time.Now().UTC().Truncate(24 * time.Hour)
	monday := today.AddDate(0, 0, 14-(int(today.Weekday())+6)%7)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, monday.Format(time.DateOnly)))
	waitForCalendarIdle(t, page)
	tries := page.Locator("[data-try]")
	require.NoError(t, expect.Locator(tries).ToHaveCount(2))
	mondayCell := page.Locator(fmt.Sprintf("#day-%s", monday.Format(time.DateOnly)))
	tuesdayCell := page.Locator(fmt.Sprintf("#day-%s", monday.AddDate(0, 0, 1).Format(time.DateOnly)))
	require.NoError(t, expect.Locator(mondayCell.Locator("[data-try]")).ToContainText("Never worn"))
	name, err := mondayCell.Locator("[data-try-name]").TextContent()
	require.NoError(t, err)

	require.NoError(t, mondayCell.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Plan %s for %s", name, monday.Format("Monday 2 January"))}).Click())
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(toast).ToContainText("Planned "+name))
	require.NoError(t, expect.Locator(mondayCell.Locator("[data-try]")).ToHaveCount(0))
	require.NoError(t, expect.Locator(mondayCell).ToContainText(name))
	require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToContainText(name))
	require.NoError(t, expect.Locator(tuesdayCell.Locator("[data-try]")).Not().ToContainText(name))

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Outfit removed"))
	require.NoError(t, expect.Locator(mondayCell.Locator("[data-try]")).ToContainText(name))
	require.NoError(t, expect.Locator(tries).ToHaveCount(2))

	waitForCalendarIdle(t, page)
	require.NoError(t, page.Locator("#"+dayButtonID(monday.AddDate(0, 0, 1))).Click())
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(panel.Locator("[data-build-first]")).ToBeVisible())
	tickOutfit(t, panel, "Spare Denim")
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dayEntries(panel)).ToHaveCount(1))
	require.NoError(t, page.Locator("#toast-container").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Outfit removed"))
	require.NoError(t, expect.Locator(dayEntries(panel)).ToHaveCount(0))
	require.NoError(t, expect.Locator(panel.Locator("[data-build-first]")).ToBeVisible())
	require.NoError(t, expect.Locator(tuesdayCell).Not().ToContainText("Planned"))
}

func waitForCalendarIdle(t *testing.T, page playwright.Page) {
	t.Helper()

	_, err := page.WaitForFunction(`() => !!window.htmx && !document.querySelector(".htmx-request, .htmx-settling, .htmx-swapping")`, nil)
	require.NoError(t, err)
}
