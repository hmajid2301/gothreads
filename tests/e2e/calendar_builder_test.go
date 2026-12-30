package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECalendar_BuilderModalPlansTomorrowAndGoesBack(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-builder@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	createItemViaAPI(t, page, "Modal Oxford", "Tops")
	createItemViaAPI(t, page, "Modal Chinos", "Bottoms")
	createItemViaAPI(t, page, "Modal Loafers", "Shoes")

	tomorrow := pinNow(t, page).Truncate(24*time.Hour).AddDate(0, 0, 1)
	calendarURL := fmt.Sprintf("%s/calendar?date=%s", webappURL, tomorrow.Format(time.DateOnly))
	gotoAndWait(t, page, calendarURL)
	waitForAlpine(t, page)
	waitForCalendarIdle(t, page)
	cell := page.Locator(fmt.Sprintf("#day-%s", tomorrow.Format(time.DateOnly)))
	require.NoError(t, cell.Locator("button[id^=day-edit-]").Click())
	panel := dayPanel(page)
	build := panel.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Build a new outfit"})
	modal := builderModal(page)

	require.NoError(t, build.Click())
	require.NoError(t, expect.Locator(modal.Locator("#outfit-planned-on")).ToHaveValue(tomorrow.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(builderPicker(page, "Tops")).ToBeVisible())
	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(modal).Not().ToBeVisible())
	require.NoError(t, expect.Locator(build).ToBeVisible())

	require.NoError(t, build.Click())
	require.NoError(t, modal.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Back to calendar"}).Click())
	require.NoError(t, expect.Locator(modal).Not().ToBeVisible())
	require.NoError(t, expect.Locator(build).ToBeVisible())

	require.NoError(t, build.Click())
	pickBuilderItem(t, page, "Tops", "Modal Oxford")
	pickBuilderItem(t, page, "Bottoms", "Modal Chinos")
	pickBuilderItem(t, page, "Shoes", "Modal Loafers")
	require.NoError(t, page.Locator("#outfit-name").Fill("Modal Monday"))
	require.NoError(t, expect.Locator(modal.Locator("#draft-status")).ToHaveText("Saved"))
	require.Equal(t, calendarURL, page.URL(), "the autosaved draft keeps the calendar URL")
	submitNewOutfit(t, page)

	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(modal).Not().ToBeVisible())
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Modal Monday"))
	require.NoError(t, expect.Locator(toast).ToContainText(fmt.Sprintf("Saved Modal Monday to Outfits and planned it for %s", tomorrow.Format("Mon 2 Jan"))))
	require.NoError(t, expect.Locator(cell).ToContainText("Modal Monday"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("Worn"))
	require.NoError(t, expect.Locator(cell.Locator("div").First()).ToHaveClass(regexp.MustCompile(`outline-primary`)))
	require.Equal(t, calendarURL, page.URL(), "saving stays on the calendar")

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Outfit removed"))
	require.NoError(t, expect.Locator(cell.Locator("[data-try]")).ToContainText("Modal Monday"))
}

func builderModal(page playwright.Page) playwright.Locator {
	return page.Locator("dialog[aria-label='New outfit']")
}
