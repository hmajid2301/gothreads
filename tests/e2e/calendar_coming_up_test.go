package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/pages"
)

func TestE2ECalendar_ComingUpOffWeekKeepsTheEditor(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-coming-up@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Harbour Layers", "white-tee", "dark-jeans", "boots")
	seedOutfitWithItems(t, email, "Orchard Knit", "grey-tee", "levis")

	today := time.Now().UTC().Truncate(24 * time.Hour)
	monday := pages.WeekGrid(today.AddDate(0, 0, -14))[0]
	target := today.AddDate(0, 0, 1)
	targetDate := target.Format(time.DateOnly)
	selectedURL := fmt.Sprintf("%s/calendar?date=%s&day=%s", webappURL, monday.Format(time.DateOnly), monday.Format(time.DateOnly))
	gotoAndWait(t, page, selectedURL)
	waitForCalendarIdle(t, page)

	search := page.Locator("#day-editor #day-picker-q")
	require.NoError(t, search.Fill("Harbour"))
	require.NoError(t, expect.Locator(page.Locator("#day-editor #day-picker-results li[data-name]")).ToHaveCount(1))
	markEditor(t, page)
	row := page.Locator(fmt.Sprintf(`#calendar-coming-up [data-coming-up-date=%q]`, targetDate))
	require.NoError(t, expect.Locator(row).ToHaveCount(1))
	launcher := page.Locator("#coming-up-pick-" + targetDate)
	require.NoError(t, expect.Locator(launcher).ToBeVisible())
	showMonth(t, page, target)
	marker := page.Locator(fmt.Sprintf(`#calendar-month a[data-month-day=%q]`, targetDate))
	targetLabel := "Show " + target.Format("Monday 2 January")
	require.NoError(t, expect.Locator(marker).ToHaveAttribute("aria-label", targetLabel))
	require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(target))).ToHaveCount(0))

	require.NoError(t, launcher.Click())
	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Pick an outfit for " + target.Format("Monday 2 January")})
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	submit := dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(submit).ToBeDisabled())
	require.NoError(t, dialog.Press("Escape"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToBeFocused())

	require.NoError(t, launcher.Click())
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	require.NoError(t, dialog.Locator(`li[data-name="Orchard Knit"] button`).Click())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(toast).ToContainText("Planned Orchard Knit"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(row).ToContainText("Orchard Knit"))
	require.NoError(t, expect.Locator(launcher).ToHaveCount(0))
	waitForCalendarIdle(t, page)
	requireEditorKept(t, page, "Harbour")
	require.Equal(t, selectedURL, page.URL())
	require.NoError(t, expect.Locator(marker).ToHaveAttribute("aria-label", targetLabel+", planned"))
	require.NoError(t, expect.Locator(page.Locator("#calendar-month-title")).ToHaveText(target.Format("January 2006")))
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(monday.Format("Monday 2 January")))

	tuesday := monday.AddDate(0, 0, 1)
	require.NoError(t, page.Locator("#"+dayButtonID(tuesday)).Click())
	require.NoError(t, page.WaitForURL(webappURL+pages.CalendarDayLink(tuesday)+"*"))
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(tuesday.Format("Monday 2 January")))
	waitForCalendarIdle(t, page)
	require.NoError(t, search.Fill("Orchard"))
	require.NoError(t, expect.Locator(page.Locator("#day-editor #day-picker-results li[data-name]")).ToHaveCount(1))
	markEditor(t, page)
	tuesdayURL := page.URL()

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Outfit removed"))
	require.NoError(t, expect.Locator(row).Not().ToContainText("Orchard Knit"))
	require.NoError(t, expect.Locator(launcher).ToBeVisible())
	waitForCalendarIdle(t, page)
	requireEditorKept(t, page, "Orchard")
	require.NoError(t, expect.Locator(marker).ToHaveAttribute("aria-label", targetLabel))
	require.Equal(t, tuesdayURL, page.URL())
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(tuesday.Format("Monday 2 January")))
}

func showMonth(t *testing.T, page playwright.Page, day time.Time) {
	t.Helper()

	title := page.Locator("#calendar-month-title")
	current, err := title.TextContent()
	require.NoError(t, err)
	if current != day.Format("January 2006") {
		require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Next month, " + day.Format("January")}).Click())
	}
	require.NoError(t, expect.Locator(title).ToHaveText(day.Format("January 2006")))
	waitForCalendarIdle(t, page)
}

func markEditor(t *testing.T, page playwright.Page) {
	t.Helper()

	_, err := page.Evaluate(`() => { document.querySelector('#day-editor #day-picker-q').dataset.testEditor = 'kept'; }`)
	require.NoError(t, err)
}

func requireEditorKept(t *testing.T, page playwright.Page, query string) {
	t.Helper()

	search := page.Locator(`#day-editor #day-picker-q[data-test-editor="kept"]`)
	require.NoError(t, expect.Locator(search).ToHaveCount(1))
	require.NoError(t, expect.Locator(search).ToHaveValue(query))
}
