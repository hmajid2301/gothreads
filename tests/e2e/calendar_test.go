package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECalendar_DrawerKeyboardFocus(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "calendar-drawer-keyboard@example.com")
	day := time.Now().UTC()
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)

	launcher := page.Locator(fmt.Sprintf("#day-%s button", day.Format(time.DateOnly)))
	dialog := page.GetByRole("dialog")
	closeButton := dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close", Exact: playwright.Bool(true)})
	buildLink := dialog.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Build an Outfit"})
	keyboard := page.Keyboard()
	require.NoError(t, launcher.Press("Enter"))
	require.NoError(t, expect.Locator(closeButton).ToBeFocused())
	require.NoError(t, keyboard.Press("Shift+Tab"))
	require.NoError(t, expect.Locator(buildLink).ToBeFocused())
	require.NoError(t, keyboard.Press("Tab"))
	require.NoError(t, expect.Locator(closeButton).ToBeFocused())
	require.NoError(t, keyboard.Press("Escape"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToBeFocused())

	require.NoError(t, launcher.Press("Enter"))
	require.NoError(t, closeButton.Press("Enter"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToBeFocused())

	require.NoError(t, launcher.Press("Enter"))
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	require.NoError(t, page.Mouse().Click(5, 5))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToBeFocused())

	require.NoError(t, page.Route("**/calendar/days/*/edit", func(route playwright.Route) {
		_ = route.Fulfill(playwright.RouteFulfillOptions{Status: playwright.Int(500)})
	}))
	response, err := page.ExpectResponse("**/calendar/days/*/edit", func() error { return launcher.Press("Enter") })
	require.NoError(t, err)
	require.Equal(t, 500, response.Status())
	require.NoError(t, expect.Locator(launcher).Not().ToHaveClass(regexp.MustCompile(`htmx-request`)))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToBeFocused())
}

func TestE2ECalendar_DrawerUsesLatestLauncher(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "calendar-drawer-race@example.com")
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=2026-02", webappURL))
	waitForAlpine(t, page)

	first := page.Locator("#day-2026-02-10 button")
	latest := page.Locator("#day-2026-02-11 button")
	firstURL := fmt.Sprintf("%s/calendar/days/2026-02-10/edit", webappURL)
	require.NoError(t, page.Route(firstURL, func(playwright.Route) {}))
	_, err := page.ExpectRequest(firstURL, func() error { return first.Press("Enter") })
	require.NoError(t, err)
	_, err = page.ExpectEvent("requestfailed", func() error { return latest.Press("Enter") }, playwright.PageExpectEventOptions{
		Predicate: func(request playwright.Request) bool { return request.URL() == firstURL },
		Timeout:   playwright.Float(3000),
	})
	require.NoError(t, err, "the latest activation should supersede the pending edit")

	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Wednesday 11 February"})
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(latest).ToBeFocused())
}

func TestE2ECalendar_DrawerFocusAfterUpdate(t *testing.T) {
	t.Parallel()

	email := fmt.Sprintf("calendar-drawer-update-%s@example.com", uuid.Must(uuid.NewV7()).String()[:18])
	page := setupTestWithLogin(t, email)
	createItemViaAPI(t, page, "Oxford Shirt", "Tops")
	createOutfitViaUI(t, page, "Weekend Oxford", "Oxford Shirt")

	today := time.Now().UTC()
	day := today.AddDate(0, 0, 2)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)

	editDay := fmt.Sprintf(`button[hx-get="/calendar/days/%s/edit"]`, day.Format(time.DateOnly))
	panelLauncher := page.Locator("#calendar-panel").Locator(editDay)
	cellLauncher := page.Locator(fmt.Sprintf("#day-%s button", day.Format(time.DateOnly)))
	dialog := page.GetByRole("dialog")
	closeButton := dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close", Exact: playwright.Bool(true)})
	require.NoError(t, page.Locator("#calendar-panel:not(.htmx-settling)").Locator(editDay).Press("Enter"))
	plan := dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)})
	require.NoError(t, plan.Click())
	require.NoError(t, expect.Locator(dialog.GetByText("Pick an outfit", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(plan).ToBeFocused())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Weekend Oxford"}).Last().Click())
	require.NoError(t, plan.Press("Enter"))
	require.NoError(t, expect.Locator(panelLauncher).ToHaveCount(0))
	require.NoError(t, expect.Locator(cellLauncher).ToBeFocused())

	require.NoError(t, cellLauncher.Press("Enter"))
	occasion := dialog.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "New occasion"})
	search := dialog.GetByRole("searchbox", playwright.LocatorGetByRoleOptions{Name: "Search outfits"})
	settling := regexp.MustCompile(`htmx-settling`)
	require.NoError(t, expect.Locator(occasion).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#day-editor")).Not().ToHaveClass(settling))
	require.NoError(t, occasion.Fill("Sunday brunch"))
	require.NoError(t, occasion.Press("Enter"))
	require.NoError(t, expect.Locator(dialog.GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: "Sunday brunch"})).ToBeVisible())
	require.NoError(t, expect.Locator(closeButton).ToBeFocused())

	require.NoError(t, expect.Locator(page.Locator("#day-occasions")).Not().ToHaveClass(settling))
	require.NoError(t, occasion.Fill("Coffee with friends"))
	require.NoError(t, search.Focus())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add", Exact: playwright.Bool(true)}).DispatchEvent("click", nil))
	require.NoError(t, expect.Locator(dialog.GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: "Coffee with friends"})).ToBeVisible())
	require.NoError(t, expect.Locator(search).ToBeFocused())
	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(cellLauncher).ToBeFocused())

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, today.Format("2006-01")))
	waitForAlpine(t, page)
	todayPanel := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Today", Exact: playwright.Bool(true)})
	editToday := todayPanel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Edit"})
	require.NoError(t, editToday.Click())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Weekend Oxford"}).Last().Click())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Log wear", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(todayPanel).ToContainText("Weekend Oxford"))
	require.NoError(t, expect.Locator(editToday).ToBeFocused())
}

func TestE2ECalendar_DrawerFocusAfterHomeRefresh(t *testing.T) {
	t.Parallel()

	email := fmt.Sprintf("calendar-drawer-home-%s@example.com", uuid.Must(uuid.NewV7()).String()[:18])
	page := setupTestWithLogin(t, email)
	createItemViaAPI(t, page, "Linen Shirt", "Tops")
	createOutfitViaUI(t, page, "Linen Layers", "Linen Shirt")
	createOutfitViaUI(t, page, "Linen Weekend", "Linen Shirt")

	today := time.Now().UTC()
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, today.Format("2006-01")))
	waitForAlpine(t, page)

	launcher := page.Locator(fmt.Sprintf("#day-%s button", today.Format(time.DateOnly)))
	dialog := page.GetByRole("dialog")
	logWear := dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Log wear", Exact: playwright.Bool(true)})
	require.NoError(t, launcher.Press("Enter"))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Linen Layers"}).Last().Click())
	require.NoError(t, logWear.Click())
	require.NoError(t, expect.Locator(launcher).ToContainText("Linen Layers"))
	require.NoError(t, expect.Locator(launcher).ToBeFocused())

	gotoAndWait(t, page, webappURL)
	waitForAlpine(t, page)
	todayCard := page.Locator("#today-card")
	changeOutfit := todayCard.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change outfit"})
	require.NoError(t, changeOutfit.Press("Enter"))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Linen Weekend"}).Last().Click())
	require.NoError(t, logWear.Click())
	require.NoError(t, expect.Locator(todayCard).ToContainText("Linen Weekend"))
	require.NoError(t, expect.Locator(changeOutfit).ToBeFocused())
	require.NoError(t, expect.Locator(todayCard).Not().ToHaveClass(regexp.MustCompile(`htmx-settling`)))

	require.NoError(t, changeOutfit.Press("Enter"))
	require.NoError(t, dialog.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "View Linen Weekend"}).Click())
	require.NoError(t, page.WaitForURL("**/outfits/*"))
	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, expect.Locator(todayCard).ToContainText("Linen Weekend"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
}

func TestE2ECalendar_PlanFutureDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "calendar-plan@example.com")

	itemName := "Plan Test Shirt"
	outfitName := "Holiday Fit"
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()+2, 15, 0, 0, 0, 0, time.UTC)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator(fmt.Sprintf("#day-%s button", day.Format(time.DateOnly))).Click())
	editor := page.Locator("#day-editor")
	require.NoError(t, expect.Locator(editor).ToContainText("All outfits"))
	require.NoError(t, editor.Locator(fmt.Sprintf("ul li button:has-text('%s')", outfitName)).First().Click())
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)}).Click())

	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned "+outfitName))
	cell := page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cell).ToContainText("Planned"))

	require.NoError(t, cell.Locator("button").Click())
	require.NoError(t, editor.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("View %s", outfitName)}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]{36}$`)))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText(outfitName))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("0×"))
}

func TestE2ECalendar_ClearWornDayRemovesWears(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "calendar-clear@example.com")

	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	itemName := "Clear Test Shirt " + suffix
	outfitName := "Clear Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 10, 0, 0, 0, 0, time.UTC)
	cellID := fmt.Sprintf("#day-%s", day.Format(time.DateOnly))
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator(cellID+" button").Click())
	editor := page.Locator("#day-editor")
	require.NoError(t, editor.Locator(fmt.Sprintf("ul li button:has-text('%s')", outfitName)).First().Click())
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Log wear", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", outfitName)))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("1×"))

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator(cellID+" button").Click())
	require.NoError(t, page.Locator("#day-editor").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Day cleared"))
	require.NoError(t, expect.Locator(page.Locator(cellID)).Not().ToContainText(outfitName))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("0×"))
}

func TestE2ECalendar_WeekView(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "calendar-week@example.com")

	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	itemName := "Week Test Shirt " + suffix
	outfitName := "Week Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month()+3, 1, 0, 0, 0, 0, time.UTC)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, month.Format("2006-01")))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Week", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?view=week&date=%s", month.Format(time.DateOnly))))
	cells := page.Locator("#calendar-grid > div[id^='day-']")
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Next week"}).Click())
	next := month.AddDate(0, 0, 7-((int(month.Weekday())+6)%7))
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?view=week&date=%s", next.Format(time.DateOnly))))
	waitForAlpine(t, page)

	cellID := fmt.Sprintf("#day-%s", next.Format(time.DateOnly))
	require.NoError(t, page.Locator(cellID+" button").Click())
	editor := page.Locator("#day-editor")
	require.NoError(t, editor.Locator(fmt.Sprintf("ul li button:has-text('%s')", outfitName)).First().Click())
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)}).Click())

	cell := page.Locator(cellID)
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cell).ToHaveClass(regexp.MustCompile(`min-h-16`)))
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Month", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?month=%s", next.Format("2006-01"))))
	require.NoError(t, expect.Locator(page.Locator(cellID)).ToContainText(outfitName))
}
