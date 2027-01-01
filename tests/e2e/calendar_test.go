package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/pages"
)

func TestE2ECalendarWeekRailSelection(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-rail@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	monday := pages.WeekGrid(pinNow(t, page).AddDate(0, 0, 14))[0]
	tuesday, wednesday := monday.AddDate(0, 0, 1), monday.AddDate(0, 0, 2)
	dateLink := func(day time.Time) playwright.Locator { return page.Locator("#" + dayButtonID(day)) }
	expectSelected := func(day time.Time) {
		t.Helper()
		require.NoError(t, expect.Locator(page.Locator("#day-editor")).ToHaveCount(1))
		require.NoError(t, expect.Locator(dateLink(day)).ToHaveAttribute("aria-current", "true"))
		require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))
	}

	gotoAndWait(t, page, webappURL+pages.CalendarDayLink(monday))
	expectSelected(monday)
	require.NoError(t, expect.Locator(page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Week dates"}).GetByRole("link")).ToHaveCount(7))
	require.NoError(t, expect.Locator(calendarCell(page, tuesday)).ToBeHidden())
	require.NoError(t, dateLink(monday).Focus())
	require.NoError(t, page.Keyboard().Press("Tab"))
	require.NoError(t, expect.Locator(dateLink(tuesday)).ToBeFocused())
	require.NoError(t, page.Keyboard().Press("Enter"))
	expectSelected(tuesday)
	require.NoError(t, expect.Locator(dateLink(tuesday)).ToBeFocused())

	for _, tt := range []struct {
		name string
		url  string
	}{
		{name: "late page", url: webappURL + pages.CalendarDayLink(monday)},
		{name: "late editor", url: fmt.Sprintf("**/calendar/days/%s/edit**", monday.Format(time.DateOnly))},
	} {
		requested := make(chan playwright.Route, 1)
		require.NoError(t, page.Route(tt.url, func(route playwright.Route) { requested <- route }))
		require.NoError(t, dateLink(monday).Click())
		var delayed playwright.Route
		select {
		case delayed = <-requested:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: first selection did not request %s", tt.name, tt.url)
		}
		require.NoError(t, dateLink(wednesday).Click())
		expectSelected(wednesday)
		_ = delayed.Continue() // A superseded request may already be aborted.
		_, err := delayed.Request().Response()
		require.NoError(t, err)
		require.NoError(t, page.Unroute(tt.url))
		waitForCalendarIdle(t, page)
		expectSelected(wednesday)
		require.Equal(t, webappURL+pages.CalendarDayLink(wednesday), page.URL(), tt.name)
	}

	for _, tt := range []struct {
		link string
		day  time.Time
	}{
		{link: "Previous week", day: monday.AddDate(0, 0, -7)},
		{link: "Next week", day: monday},
	} {
		require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: tt.link}).Click())
		expectSelected(tt.day)
	}
	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= document.documentElement.clientWidth`)
	require.NoError(t, err)
	assert.Equal(t, true, fits)
}

func TestE2ECalendar_PaneLogsSeveralOutfits(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-pane@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Pane Shirt " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createItemViaAPI(t, page, "Pane Joggers "+suffix, "Bottoms")
	createOutfitViaUI(t, page, "Office Oxford", itemName)
	createOutfitViaUI(t, page, "Sofa Joggers", "Pane Joggers "+suffix)

	day := time.Now().UTC().AddDate(0, 0, -1)
	cell := openCalendarDay(t, page, day)
	pane := dayPanel(page)
	require.NoError(t, expect.Locator(pane).ToContainText(day.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(pane.Locator("[data-build-first]")).ToContainText("Build what you wore"))

	tickOutfit(t, pane, "Office Oxford")
	tickOutfit(t, pane, "Sofa Joggers")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (2)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged 2 outfits as worn"))
	previews := cell.Locator("[data-week-outfit]")
	require.NoError(t, expect.Locator(previews).ToHaveCount(2))
	require.NoError(t, expect.Locator(previews.First()).ToContainText("Office Oxford"))
	require.NoError(t, expect.Locator(previews.Nth(1)).ToContainText("Sofa Joggers"))
	require.NoError(t, expect.Locator(pane.Locator(`li[data-name="Office Oxford"]`)).ToHaveCount(0))
	require.NoError(t, expectWearCount(t, page, itemName, "Worn once"))

	cell = openCalendarDay(t, page, day)
	entry := pane.Locator("article").Filter(playwright.LocatorFilterOptions{HasText: "Sofa Joggers"})
	require.NoError(t, entry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "＋ occasion"}).Click())
	newOccasion := entry.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "New occasion"})
	require.NoError(t, newOccasion.Fill("Gaming night"))
	require.NoError(t, newOccasion.Press("Enter"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Added Gaming night"))
	require.NoError(t, expect.Locator(pane.Locator("article").Filter(playwright.LocatorFilterOptions{HasText: "Sofa Joggers"})).ToContainText("Gaming night"))

	office := pane.Locator("article").Filter(playwright.LocatorFilterOptions{HasText: "Office Oxford"})
	require.NoError(t, office.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Office Oxford from this day"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Outfit removed"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("Office Oxford"))
	require.NoError(t, expect.Locator(cell).ToContainText("Sofa Joggers"))
	require.NoError(t, expect.Locator(cell).ToContainText("Gaming night"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("more"))
	require.NoError(t, expectWearCount(t, page, itemName, "Not worn yet"))
}

func TestE2ECalendar_PlanFutureDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-plan@example.com"))
	itemName := "Plan Test Shirt " + uuid.Must(uuid.NewV4()).String()[:8]
	outfitName := "Holiday Fit"
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()+2, 15, 0, 0, 0, 0, time.UTC)
	cell := openCalendarDay(t, page, day)
	pane := dayPanel(page)
	require.NoError(t, expect.Locator(pane).ToContainText("Upcoming"))
	build := pane.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Build a new outfit"})
	require.NoError(t, expect.Locator(build).ToHaveAttribute("href", fmt.Sprintf("/outfits/new?date=%s", day.Format(time.DateOnly))))
	require.NoError(t, expect.Locator(pane).ToContainText("or reuse one"))
	require.NoError(t, expect.Locator(pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)})).ToBeDisabled())

	tickOutfit(t, pane, outfitName)
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned "+outfitName))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(pane).ToContainText("Planned"))
	require.NoError(t, expect.Locator(pane).Not().ToContainText("Mark worn"))

	require.NoError(t, dayEntries(pane).GetByRole("link", playwright.LocatorGetByRoleOptions{Name: outfitName}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]{36}$`)))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText(outfitName))
	require.NoError(t, expectWearCount(t, page, itemName, "Not worn yet"))
}

func TestE2ECalendar_TomorrowIsPlanned(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-tomorrow@example.com"))
	itemName := "Tomorrow Shirt " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, "Tomorrow Fit", itemName)

	cell := openCalendarDay(t, page, time.Now().AddDate(0, 0, 1))
	pane := dayPanel(page)
	tickOutfit(t, pane, "Tomorrow Fit")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned Tomorrow Fit"))
	require.NoError(t, expect.Locator(cell).ToContainText("Tomorrow Fit"))
	require.NoError(t, expectWearCount(t, page, itemName, "Not worn yet"))
}

func TestE2ECalendar_FillButtonFollowsDayEdits(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-fill-count@example.com"))
	itemName := "Fill Count Shirt " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, "Fill Count Fit", itemName)
	fill := page.Locator("#calendar-fill").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^(Fill \d+ empty days?|Nothing to fill)$`)})
	today := time.Now().UTC()
	tomorrow := today.AddDate(0, 0, 1)
	empty := daysAheadInWeek(today, tomorrow)

	cell := openCalendarDay(t, page, tomorrow)
	pane := dayPanel(page)
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty)))

	tickOutfit(t, pane, "Fill Count Fit")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(cell).ToContainText("Fill Count Fit"))
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty-1)))

	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Fill Count Fit from this day"}).Click())
	require.NoError(t, expect.Locator(cell.Locator("[data-week-outfit]")).ToHaveCount(0))
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty)))
	require.NoError(t, expect.Locator(fill).ToBeEnabled())
	require.NoError(t, expect.Locator(pane.Locator("[data-build-first]")).ToBeVisible())

	require.NoError(t, fill.Click())
	require.NoError(t, expect.Locator(calendarCell(page, tomorrow)).ToContainText("Fill Count Fit"))
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty-1)))
}

func TestE2ECalendar_PhoneEditorPlansInline(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-panel-phone@example.com"))
	itemName := "Panel Phone Shirt " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, "Phone Panel Fit", itemName)
	require.NoError(t, page.SetViewportSize(390, 844))

	day := time.Now().UTC().AddDate(0, 0, 3)
	cell := openCalendarDay(t, page, day)
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(panel).ToContainText(day.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(page.Locator(`dialog[aria-labelledby="day-editor-title"]`)).ToHaveCount(0))
	require.NoError(t, expect.Locator(panel.GetByRole("navigation", playwright.LocatorGetByRoleOptions{Name: "Move between days"})).ToBeVisible())

	tickOutfit(t, panel, "Phone Panel Fit")
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Phone Panel Fit"))
	require.NoError(t, expect.Locator(cell.Locator("[data-planned]")).ToHaveCount(1))
}

func TestE2ECalendar_HomeChangeOutfitUsesPane(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-home@example.com"))
	itemName := "Home Shirt " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	poloName := "Home Polo " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, poloName, "Tops")
	createOutfitViaUI(t, page, "Linen Layers", itemName)
	createOutfitViaUI(t, page, "Linen Weekend", poloName)

	openCalendarDay(t, page, time.Now().UTC())
	pane := dayPanel(page)
	tickOutfit(t, pane, "Linen Layers")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dayEntries(pane)).ToHaveCount(1))

	gotoAndWait(t, page, webappURL)
	waitForAlpine(t, page)
	todayCard := page.Locator("#today-card")
	require.NoError(t, expect.Locator(todayCard).ToContainText("Linen Layers"))

	changeOutfit := todayCard.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change outfit"})
	dialog := page.GetByRole("dialog")
	require.NoError(t, changeOutfit.Click())
	require.NoError(t, expect.Locator(dialog).ToContainText("Linen Layers"))
	tickOutfit(t, dialog, "Linen Weekend")
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dayEntries(dialog)).ToHaveCount(2))
}

func TestE2ECalendar_WeekView(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-week@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Week Test Shirt " + suffix
	outfitName := "Week Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month()+3, 1, 0, 0, 0, 0, time.UTC)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=month&date=%s", webappURL, month.Format(time.DateOnly)))
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?date=%s", month.Format(time.DateOnly))))
	cells := page.Locator(weekPreviewSelector)
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Month", Exact: playwright.Bool(true)})).ToHaveCount(0))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Next week"}).Click())
	next := month.AddDate(0, 0, 7-((int(month.Weekday())+6)%7))
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?date=%s", next.Format(time.DateOnly))))
	waitForAlpine(t, page)
	waitForCalendarIdle(t, page)

	require.NoError(t, page.Locator("#"+dayButtonID(next)).Click())
	pane := page.Locator("#day-editor")
	require.NoError(t, expect.Locator(pane).ToContainText(next.Format("Monday 2 January")))
	tickOutfit(t, pane, outfitName)
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned "+outfitName))

	cell := page.Locator(fmt.Sprintf("#day-%s", next.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell.Locator("[data-try]")).ToHaveCount(0))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("[data-month-day='%s'] [data-day-status]", next.Format(time.DateOnly)))).ToHaveAttribute("data-day-status", "planned"))
}

func TestE2ECalendar_OpensOnWeekWithSmallMonth(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-week-default@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Glance Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers", "cap")
	logOutfitsToday(t, page, "Glance Market Run")
	require.NoError(t, page.SetViewportSize(1440, 900))
	today := time.Now().UTC()

	gotoAndWait(t, page, webappURL+"/calendar")
	require.NoError(t, expect.Locator(page.Locator(weekPreviewSelector)).ToHaveCount(7))
	cell := page.Locator("#day-" + today.Format(time.DateOnly))
	require.NoError(t, expect.Locator(cell).ToContainText("Glance Market Run"))
	for _, slot := range []string{"outer layer", "top", "bottom", "shoes"} {
		require.NoError(t, expect.Locator(cell.Locator(fmt.Sprintf("[data-slot='%s']", slot))).ToBeVisible())
	}
	require.NoError(t, expect.Locator(dayPanel(page)).ToContainText(today.Format("Monday 2 January")))

	month := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: today.Format("January 2006")})
	require.NoError(t, expect.Locator(month).ToBeVisible())
	require.NoError(t, expect.Locator(month.Locator("[data-shown-week] [data-month-day]")).ToHaveCount(7))
	require.NoError(t, expect.Locator(month.Locator(fmt.Sprintf("[data-shown-week] [data-month-day='%s']", today.Format(time.DateOnly)))).ToHaveAttribute("aria-current", "date"))
	worn := month.Locator(fmt.Sprintf("[data-month-day='%s'] [data-day-status='worn']", today.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(worn).ToHaveCSS("width", "14px"))
	require.NoError(t, expect.Locator(worn.Locator("> span")).ToHaveCSS("width", "12px"))
	empty := month.Locator("[data-month-day] [data-day-status='']").First()
	require.NoError(t, expect.Locator(empty).ToHaveCSS("height", "14px"))
	require.NoError(t, expect.Locator(empty.Locator("> span")).ToHaveCount(0))
	require.NoError(t, expect.Locator(month.GetByRole("list", playwright.LocatorGetByRoleOptions{Name: "Calendar key"})).ToContainText("needs attention"))

	before := page.URL()
	previous := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, month.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Previous month, %s", previous.Format("January"))}).Click())
	require.NoError(t, expect.Locator(page.Locator("#calendar-month-title")).ToHaveText(previous.Format("January 2006")))
	require.Equal(t, before, page.URL(), "paging the small month leaves the week alone")
	require.NoError(t, expect.Locator(cell).ToContainText("Glance Market Run"))
}

func TestE2ECalendar_SmallMonthOpensTheWeekOfADay(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-small-month@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Small Month Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	logOutfitsToday(t, page, "Small Month Run")
	require.NoError(t, page.SetViewportSize(1440, 900))
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := today.AddDate(0, 0, -14)
	if day.Month() != today.Month() {
		day = today.AddDate(0, 0, 14)
	}

	gotoAndWait(t, page, webappURL+"/calendar")
	waitForAlpine(t, page)
	waitForCalendarIdle(t, page)
	require.NoError(t, expect.Locator(dayPanel(page)).ToContainText(today.Format("Monday 2 January")))

	link := page.Locator(fmt.Sprintf("#calendar-month [data-month-day='%s']", day.Format(time.DateOnly)))
	stepTo(t, page, func() error { return link.Click() }, day)
	week := pages.WeekGrid(day)
	require.NoError(t, expect.Locator(page.Locator(weekPreviewSelector).First()).ToHaveAttribute("id", "day-"+week[0].Format(time.DateOnly)))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToHaveText(pages.WeekHeading(week)))
	require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(day))).ToHaveAttribute("aria-current", "true"))
	require.NoError(t, expect.Locator(page.Locator("#calendar-page [aria-current='date']")).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#calendar-month [data-month-day='%s']", today.Format(time.DateOnly)))).ToHaveAttribute("aria-current", "date"))
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#calendar-month [data-shown-week] [data-month-day='%s']", day.Format(time.DateOnly)))).ToHaveCount(1))

	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL("**/calendar"))
	require.NoError(t, expect.Locator(page.Locator("#day-"+today.Format(time.DateOnly))).ToContainText("Small Month Run"))
}

func TestE2ECalendar_SmallMonthKeyboard(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name          string
		width, height int
		showToggle    bool
	}{
		{name: "desktop", width: 1440, height: 900},
		{name: "phone", width: 390, height: 844, showToggle: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page := setupTestWithLogin(t, uniqueEmail("calendar-month-keyboard@example.com"))
			require.NoError(t, page.SetViewportSize(tt.width, tt.height))
			day := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
			gotoAndWait(t, page, webappURL+pages.CalendarDayLink(day))
			waitForAlpine(t, page)
			waitForCalendarIdle(t, page)

			month := page.Locator("#calendar-month")
			previous := month.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Previous month, November"})
			next := month.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Next month, January"})
			keyboard := page.Keyboard()
			require.NoError(t, previous.Focus())
			require.NoError(t, keyboard.Press("Tab"))
			require.NoError(t, expect.Locator(next).ToBeFocused())
			require.NoError(t, keyboard.Press("Shift+Tab"))
			require.NoError(t, expect.Locator(previous).ToBeFocused())
			require.NoError(t, keyboard.Press("Enter"))
			require.NoError(t, expect.Locator(month.GetByRole("heading")).ToHaveText("November 2026"))
			require.Equal(t, webappURL+pages.CalendarDayLink(day), page.URL())

			require.NoError(t, month.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Next month, December"}).Focus())
			require.NoError(t, keyboard.Press("Tab"))
			if tt.showToggle {
				require.NoError(t, expect.Locator(month.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show the month"})).ToBeFocused())
				require.NoError(t, keyboard.Press("Tab"))
			}
			first := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
			link := month.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Show Monday 26 October"})
			require.NoError(t, expect.Locator(link).ToBeFocused())
			stepTo(t, page, func() error { return keyboard.Press("Enter") }, first)
		})
	}
}

func TestE2ECalendar_OverviewFollowsEditorOnPhones(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-week-rows@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Rows Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	logOutfitsToday(t, page, "Rows Market Run")
	require.NoError(t, page.SetViewportSize(390, 844))
	today := time.Now().UTC()

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, today.Format(time.DateOnly)))
	waitForAlpine(t, page)
	waitForCalendarIdle(t, page)
	require.NoError(t, expect.Locator(page.Locator(weekPreviewSelector+":visible")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#day-editor")).ToHaveCount(1))
	require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToContainText("Rows Market Run"))
	dates := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Week dates"}).GetByRole("link")
	require.NoError(t, expect.Locator(dates).ToHaveCount(7))
	for i := range 7 {
		require.NoError(t, expect.Locator(dates.Nth(i)).ToBeInViewport())
	}
	require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(today))).ToHaveAttribute("aria-current", "date"))

	layout, err := page.Evaluate(`() => {
		const editor = document.getElementById('day-editor').getBoundingClientRect();
		const month = document.getElementById('calendar-month').getBoundingClientRect();
		return editor.height > 0 && editor.bottom <= month.top;
	}`)
	require.NoError(t, err)
	assert.Equal(t, true, layout, "the editor should be above the overview")

	body := page.Locator("#calendar-month-body")
	toggle := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Show the month"})
	require.NoError(t, expect.Locator(body).ToBeVisible())
	require.NoError(t, toggle.Click())
	require.NoError(t, expect.Locator(toggle).ToHaveAttribute("aria-expanded", "false"))
	require.NoError(t, expect.Locator(body).ToBeHidden())
	require.NoError(t, toggle.Click())
	require.NoError(t, expect.Locator(body).ToBeVisible())

	require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToContainText("Rows Market Run"))
}

func TestE2ECalendar_OverviewFitsTheGopher(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name          string
		width, height int
	}{
		{name: "phone", width: 390, height: 844},
		{name: "narrow desktop", width: 1024, height: 900},
		{name: "laptop", width: 1280, height: 900},
		{name: "desktop", width: 1440, height: 900},
	} {
		t.Run(tt.name, func(t *testing.T) {
			email := uniqueEmail("calendar-overview-gopher@example.com")
			page := setupTestWithLogin(t, email)
			seedOutfitWithItems(t, email, "Overview Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
			logOutfitsToday(t, page, "Overview Market Run")
			require.NoError(t, page.SetViewportSize(tt.width, tt.height))

			gotoAndWait(t, page, webappURL+"/calendar")
			waitForAlpine(t, page)
			waitForCalendarIdle(t, page)
			gopher := page.Locator("#calendar-gopher")
			require.NoError(t, expect.Locator(gopher.Locator("figcaption")).ToContainText("Overview Market Run"))
			require.NoError(t, expect.Locator(page.Locator("#calendar-plan-ahead")).ToBeVisible())

			result, err := gopher.Evaluate(`async figure => {
				await document.fonts.ready;
				const box = figure.getBoundingClientRect();
				const image = figure.firstElementChild.getBoundingClientRect();
				const caption = figure.querySelector('figcaption').getBoundingClientRect();
				const style = getComputedStyle(figure);
				const content = figure.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
				const { scrollWidth, clientWidth } = document.documentElement;
				return {
					figure: Math.round(box.width),
					content: Math.round(content),
					image: Math.round(image.width),
					imageInside: image.left >= box.left && image.right <= box.right,
					caption: Math.round(caption.width),
					fitsImage: content >= image.width,
					desktopImage: image.width >= 144,
					captionRoom: caption.width > 80,
					captionInside: caption.right <= box.right,
					fitsViewport: scrollWidth <= clientWidth,
				};
			}`, nil)
			require.NoError(t, err)
			layout, ok := result.(map[string]any)
			require.True(t, ok, "unexpected layout result: %v", result)
			assert.Equal(t, true, layout["fitsImage"], "the gopher card is narrower than its image: %v", layout)
			assert.Equal(t, true, layout["imageInside"], "the gopher image spills out of its card: %v", layout)
			assert.Equal(t, true, layout["captionRoom"], "the gopher caption is squeezed: %v", layout)
			assert.Equal(t, true, layout["captionInside"], "the gopher caption spills out of its card: %v", layout)
			assert.Equal(t, true, layout["fitsViewport"], "the page scrolls sideways: %v", layout)
			if tt.width >= 1024 {
				assert.Equal(t, true, layout["desktopImage"], "the desktop gopher is too small for its card: %v", layout)
			}
		})
	}
}

func TestE2ECalendar_TabOrderFollowsTheLayout(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name          string
		width, height int
		want          []string
	}{
		{name: "phone", width: 390, height: 844, want: []string{"dates", "editor", "month", "plan", "trip"}},
		{name: "desktop", width: 1440, height: 900, want: []string{"skip", "dates", "editor", "month", "plan", "trip"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			email := uniqueEmail("calendar-tab-order@example.com")
			page := setupTestWithLogin(t, email)
			seedOutfitWithItems(t, email, "Tab Order Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
			logOutfitsToday(t, page, "Tab Order Market Run")
			today := time.Now().UTC().Truncate(24 * time.Hour)
			createCalendarTrip(t, page, today.AddDate(0, 0, 2), today.AddDate(0, 0, 4))
			require.NoError(t, page.SetViewportSize(tt.width, tt.height))

			gotoAndWait(t, page, webappURL+pages.CalendarDayLink(today))
			waitForAlpine(t, page)
			waitForCalendarIdle(t, page)
			require.NoError(t, expect.Locator(page.Locator("#calendar-trip-forecast")).ToBeVisible())

			stops := tabThroughCalendar(t, page)
			var sections []string
			var tops []float64
			for _, stop := range stops {
				if stop.section == "other" || (len(sections) > 0 && sections[len(sections)-1] == stop.section) {
					continue
				}
				sections = append(sections, stop.section)
				tops = append(tops, stop.top)
			}
			require.Equal(t, tt.want, sections, "tab stops: %v", stops)

			skips := page.Locator("[data-calendar-skip]")
			if tt.width < 1024 {
				require.NoError(t, expect.Locator(skips).ToHaveCount(2))
				for i := range 2 {
					require.NoError(t, expect.Locator(skips.Nth(i)).ToBeHidden())
				}
				assert.IsIncreasing(t, tops, "phone tab order should follow the page from top to bottom: %v", stops)
				return
			}

			assert.Less(t, tops[3], tops[1], "the desktop overview sits above the week, so it needs a skip link: %v", stops)
			overview := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Skip to overview"})
			week := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Skip to week"})
			focusBeforeCalendar(t, page)
			require.NoError(t, page.Keyboard().Press("Tab"))
			require.NoError(t, expect.Locator(overview).ToBeFocused())
			require.NoError(t, expect.Locator(overview).ToBeInViewport())
			box, err := overview.BoundingBox()
			require.NoError(t, err)
			assert.Greater(t, box.Width, float64(40), "a focused skip link must be visible")

			require.NoError(t, page.Keyboard().Press("Enter"))
			require.NoError(t, page.Keyboard().Press("Tab"))
			require.NoError(t, expect.Locator(page.Locator("#calendar-month :focus")).ToHaveCount(1))

			require.NoError(t, week.Focus())
			require.NoError(t, expect.Locator(week).ToBeInViewport())
			require.NoError(t, page.Keyboard().Press("Enter"))
			require.NoError(t, page.Keyboard().Press("Tab"))
			require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(pages.WeekGrid(today)[0]))).ToBeFocused())
		})
	}
}

func TestE2ECalendar_WeekViewFitsMobile(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-week-mobile@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Mobile Week Shirt " + suffix
	outfitName := "Burgundy Cable Knit Work Outfit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)
	logOutfitsToday(t, page, outfitName)

	require.NoError(t, page.SetViewportSize(390, 844))
	today := time.Now().UTC()
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, today.Format(time.DateOnly)))
	cell := page.Locator("#day-editor")
	require.NoError(t, expect.Locator(dayEntries(cell)).ToContainText(outfitName))

	result, err := cell.Evaluate(`async cell => {
		await document.fonts.ready;
		const { scrollWidth, clientWidth } = document.documentElement;
		const right = cell.getBoundingClientRect().right;
		const chips = [...cell.querySelectorAll('[data-week-slots], [title]')].map(a => Math.round(a.getBoundingClientRect().right));
		return { fitsViewport: scrollWidth <= clientWidth, cellRight: Math.round(right), chips, chipsInside: chips.every(r => r <= right) };
	}`, nil)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, true, layout["fitsViewport"], "page widths: %v", layout)
	assert.Equal(t, true, layout["chipsInside"], "outfit chips extend past the day: %v", layout)
}

func TestE2ECalendar_QuietWeekOnMobile(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-quiet-mobile@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	nextWeek := pages.WeekGrid(time.Now().UTC().AddDate(0, 0, 7))[0]

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, nextWeek.Format(time.DateOnly)))

	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(nextWeek.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(dayPanel(page).Locator("[data-build-first]")).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fillButtonName(7)})).ToBeEnabled())
	require.NoError(t, expect.Locator(page.GetByRole("list", playwright.PageGetByRoleOptions{Name: "Calendar key"})).ToContainText("needs attention"))

	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= document.documentElement.clientWidth`)
	require.NoError(t, err)
	assert.Equal(t, true, fits, "the week should fit a phone")
}

func TestE2ECalendar_WeekColumnsOnDesktop(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-week-columns@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 900))
	nextWeek := time.Now().UTC().AddDate(0, 0, 7)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, nextWeek.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(page.Locator(weekPreviewSelector)).ToHaveCount(7))

	result, err := page.Evaluate(`selector => {
		const rects = [...document.querySelectorAll(selector)].map(c => c.getBoundingClientRect());
		const editor = document.getElementById('day-editor');
		const selected = document.getElementById('day-' + editor.dataset.calendarEditor).getBoundingClientRect();
		const panel = editor.getBoundingClientRect();
		return {
			oneRow: new Set(rects.map(r => Math.round(r.top))).size === 1,
			fitsViewport: rects.every(r => r.right <= innerWidth),
			aligned: Math.abs(panel.left - selected.left) < 3 && Math.abs(panel.right - selected.right) < 3 && panel.top >= selected.bottom,
			expanded: selected.width > rects[1].width,
		};
	}`, weekPreviewSelector)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, true, layout["oneRow"], "week days should sit side by side: %v", layout)
	assert.Equal(t, true, layout["fitsViewport"], "week columns should fit the viewport: %v", layout)
	assert.Equal(t, true, layout["aligned"], "editor should align under the selected date: %v", layout)
	assert.Equal(t, true, layout["expanded"], "selected column should expand: %v", layout)
	require.NoError(t, expect.Locator(page.Locator("#day-"+nextWeek.Format(time.DateOnly))).ToContainText("＋ Plan"))
}

func TestE2ECalendar_EditorStepsBetweenDaysOnDesktop(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-panel-desktop@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Panel Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	today := time.Now().UTC()
	logOutfitsToday(t, page, "Panel Market Run")
	other := today.AddDate(0, 0, 1)
	if today.Weekday() == time.Sunday {
		other = today.AddDate(0, 0, -1)
	}

	openCalendarDay(t, page, today)
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Panel Market Run"))
	for _, day := range []time.Time{other, today} {
		step := panel.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("day, %s", day.Format("Monday 2 January"))})
		stepTo(t, page, func() error { return step.Click() }, day)
		current := "true"
		if day.Equal(today) {
			current = "date"
		}
		require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(day))).ToHaveAttribute("aria-current", current))
	}
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Panel Market Run"))
}

func TestE2ECalendar_EditorCrossesIntoTheNextWeek(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-week-step@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Step Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	monday := pages.WeekGrid(time.Now().UTC().AddDate(0, 0, 14))[0]
	sunday := monday.AddDate(0, 0, 6)

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?day=%s", webappURL, sunday.Format(time.DateOnly)))
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(panel).ToContainText(sunday.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(panel.Locator("[data-build-first]")).ToContainText("Build a new outfit"))
	next := sunday.AddDate(0, 0, 1)
	step := panel.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Next day, " + next.Format("Monday 2 January")})
	stepTo(t, page, func() error { return step.Click() }, next)
	require.NoError(t, expect.Locator(page.Locator(weekPreviewSelector).First()).ToHaveAttribute("id", "day-"+next.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(next))).ToHaveAttribute("aria-current", "true"))

	search := panel.GetByRole("searchbox", playwright.LocatorGetByRoleOptions{Name: "Search outfits"})
	require.NoError(t, search.Fill("Step"))
	require.NoError(t, page.Keyboard().Press("ArrowLeft"))
	require.NoError(t, expect.Locator(search).ToBeFocused())
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(next.Format("Monday 2 January")))
}

func TestE2ECalendar_PanelSpellsOutConflict(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-panel-conflict@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Rainy Commute", "chambray", "dark-jeans", "boots")
	seedOutfitWithItems(t, email, "Gig Shoes", "court")
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day, due := today.AddDate(0, 0, 2), today.AddDate(0, 0, 4)

	bootsID := strings.TrimPrefix(itemHref(t, page, "Brown Work Boots"), "/items/")
	resp, err := page.Request().Post(webappURL+"/repairs", playwright.APIRequestContextPostOptions{Data: map[string]string{
		"item_id": bootsID, "mode": "away", "kind": "shoe_repair", "description": "Resole", "done_by": "The Camden Cobbler", "due_on": due.Format(time.DateOnly),
	}})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	cell := openCalendarDay(t, page, day)
	panel := dayPanel(page)
	tickOutfit(t, panel, "Rainy Commute")
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())

	conflict := panel.Locator("[data-conflict]")
	require.NoError(t, expect.Locator(conflict).ToContainText("Brown Work Boots · at The Camden Cobbler"))
	require.NoError(t, expect.Locator(conflict).ToContainText(fmt.Sprintf("Due back %s, two days after this.", due.Format("2 Jan"))))
	require.NoError(t, expect.Locator(cell.Locator("[data-day-warnings]")).ToHaveCount(1))
	clipped, err := conflict.Evaluate(`el => el.matches('.truncate') || !!el.querySelector('.truncate') || [...el.querySelectorAll('p')].some(p => p.scrollWidth > p.clientWidth)`, nil)
	require.NoError(t, err)
	assert.Equal(t, false, clipped, "the conflict sentence should wrap, not truncate")

	require.NoError(t, conflict.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Swap for White Court Sneakers"}).Click())
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(toast).ToContainText("Swapped · now Chambray Shirt + Dark Straight Jeans"))
	require.NoError(t, expect.Locator(conflict).ToHaveCount(0))
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Chambray Shirt + Dark Straight Jeans"))
	require.NoError(t, expect.Locator(cell.Locator("[data-day-warnings]")).ToHaveCount(0))

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(conflict).ToContainText("Brown Work Boots · at The Camden Cobbler"))
	require.NoError(t, expect.Locator(cell.Locator("[data-day-warnings]")).ToHaveCount(1))

	require.NoError(t, conflict.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change outfit"}).Click())
	require.NoError(t, expect.Locator(panel.GetByRole("searchbox", playwright.LocatorGetByRoleOptions{Name: "Search outfits"})).ToBeFocused())
}

func TestE2ECalendar_WarnsAboutRepeatsAndSwapsFromTheList(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-warnings@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Tee and Jeans", "white-tee", "dark-jeans", "boots")
	seedOutfitWithItems(t, email, "Spare Denim", "grey-tee", "levis")
	today := time.Now().UTC().Truncate(24 * time.Hour)
	logOutfitsToday(t, page, "Tee and Jeans")
	for _, offset := range []int{1, 2} {
		openCalendarDay(t, page, today.AddDate(0, 0, offset))
		panel := dayPanel(page)
		tickOutfit(t, panel, "Tee and Jeans")
		require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
		require.NoError(t, expect.Locator(dayEntries(panel)).ToHaveCount(1))
	}

	day := today.AddDate(0, 0, 2)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?day=%s", webappURL, day.Format(time.DateOnly)))
	panel := dayPanel(page)
	chip := page.Locator(fmt.Sprintf("#day-warnings-%s [data-day-warnings]", day.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(chip).ToContainText("⚠ 2"))
	require.NoError(t, expect.Locator(chip).ToHaveAttribute("title", "White Crew Tee 3 days running\nDark Straight Jeans 3 days running"))
	streaks := panel.Locator(`[data-warning="streak"]`)
	require.NoError(t, expect.Locator(streaks).ToHaveCount(2))
	jeans := streaks.Filter(playwright.LocatorFilterOptions{HasText: "Dark Straight Jeans · 3 days running"})
	require.NoError(t, expect.Locator(jeans).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#day-warnings-%s [data-day-warnings]", today.AddDate(0, 0, 1).Format(time.DateOnly)))).ToHaveCount(0))

	require.NoError(t, jeans.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Other pieces"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText("Swap your Dark Straight Jeans"))
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "← Back to the day"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))

	require.NoError(t, jeans.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Other pieces"}).Click())
	require.NoError(t, panel.GetByRole("button").Filter(playwright.LocatorFilterOptions{HasText: "Levi's 501 Stack"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Swapped · now"))
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(streaks).ToHaveCount(1))
	require.NoError(t, expect.Locator(streaks).ToContainText("White Crew Tee · 3 days running"))
	require.NoError(t, expect.Locator(chip).ToContainText("⚠ 1"))
}

func TestE2ECalendar_MonthCellShowsCoreItems(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-core-items@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Market Plus Cap", "bomber", "white-tee", "dark-jeans", "tan-sneakers", "cap")

	cell := logOutfitsToday(t, page, "Market Plus Cap")

	collage := cell.Locator("[data-outfit-collage]:visible")
	require.NoError(t, expect.Locator(collage).ToHaveAttribute("aria-label", "Rust Bomber Jacket, White Crew Tee, Dark Straight Jeans, Tan Leather Sneakers"))
	require.NoError(t, expect.Locator(collage.Locator("img")).ToHaveCount(4))
	require.NoError(t, expect.Locator(cell).Not().ToContainText(regexp.MustCompile(`\+\d`)))
}

func TestE2ECalendar_TwoOutfitsShowBothPreviews(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-strips@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Strip Market", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	seedOutfitWithItems(t, email, "Strip Gig", "leather", "grey-tee", "levis", "court", "cap")

	cell := logOutfitsToday(t, page, "Strip Market", "Strip Gig")

	previews := cell.Locator("[data-week-outfit]")
	require.NoError(t, expect.Locator(previews.First()).ToContainText("Strip Market"))
	require.NoError(t, expect.Locator(previews.Nth(1)).ToContainText("Strip Gig"))
	require.NoError(t, expect.Locator(cell.Locator("[data-outfit-collage]:visible")).ToHaveCount(2))
	require.NoError(t, expect.Locator(cell.Locator("img:visible")).ToHaveCount(8))
}

func TestE2EOutfitPreview_HomeAndOutfitsShowEveryCoreItem(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("preview-five@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Five Piece", "leather", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	core := []string{"Black Leather Jacket", "Rust Bomber Jacket", "White Crew Tee", "Dark Straight Jeans", "Tan Leather Sneakers"}

	logOutfitsToday(t, page, "Five Piece")

	gotoAndWait(t, page, webappURL)
	todayCard := page.Locator("#today-card")
	require.NoError(t, expect.Locator(todayCard).ToContainText("Five Piece"))
	for _, name := range core {
		require.NoError(t, expect.Locator(todayCard.Locator(fmt.Sprintf("img[alt=%q]", name))).ToBeVisible())
	}

	gotoAndWait(t, page, webappURL+"/outfits")
	card := page.Locator("a[data-nav-card]").Filter(playwright.LocatorFilterOptions{HasText: "Five Piece"})
	for _, name := range core {
		require.NoError(t, expect.Locator(card.Locator(fmt.Sprintf("img[alt=%q]", name)).First()).ToBeVisible())
	}
}

func seedOutfitWithItems(t *testing.T, email, name string, itemKeys ...string) {
	t.Helper()

	user := resolveUser(t, email)
	ids, err := seed.LoadItems(t.Context(), seedPool, seedS3, user.ID, itemKeys...)
	require.NoError(t, err)
	itemIDs := make([]uuid.UUID, len(itemKeys))
	for i, key := range itemKeys {
		itemIDs[i] = ids[key]
	}
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err = db.New(seedPool).CreateOutfit(ctx, db.CreateOutfitParams{UserID: user.ID, Name: name, ItemIds: itemIDs, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
}

func logOutfitsToday(t *testing.T, page playwright.Page, names ...string) playwright.Locator {
	t.Helper()
	return logOutfitsOn(t, page, time.Now().UTC(), names...)
}

func logOutfitsOn(t *testing.T, page playwright.Page, day time.Time, names ...string) playwright.Locator {
	t.Helper()

	cell := openCalendarDay(t, page, day)
	panel := dayPanel(page)
	for _, name := range names {
		tickOutfit(t, panel, name)
	}
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Wore it (%d)", len(names)), Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dayEntries(panel)).ToHaveCount(len(names)))
	return cell
}

func openCalendarDay(t *testing.T, page playwright.Page, day time.Time) playwright.Locator {
	t.Helper()

	gotoAndWait(t, page, webappURL+pages.CalendarDayLink(day))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))
	waitForCalendarIdle(t, page)
	return calendarCell(page, day)
}

func dayPanel(page playwright.Page) playwright.Locator {
	return page.Locator("#day-editor")
}

func stepTo(t *testing.T, page playwright.Page, step func() error, day time.Time) {
	t.Helper()

	require.NoError(t, step())
	require.NoError(t, page.WaitForURL(webappURL+pages.CalendarDayLink(day)))
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))
}

const weekPreviewSelector = "#calendar-grid > div > div[id^='day-']"

func dayButtonID(day time.Time) string {
	return fmt.Sprintf("day-edit-%s", day.Format(time.DateOnly))
}

func tickOutfit(t *testing.T, scope playwright.Locator, name string) {
	t.Helper()

	add := scope.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "＋ Add another outfit"})
	if visible, err := add.IsVisible(); err == nil && visible {
		require.NoError(t, add.Click())
	}
	require.NoError(t, scope.Locator(fmt.Sprintf(`li[data-name=%q] button`, name)).Click())
}

func expectWearCount(t *testing.T, page playwright.Page, itemName, want string) error {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	return expect.Locator(page.Locator("#item-sentence-wears")).ToContainText(want)
}

func dayEntries(scope playwright.Locator) playwright.Locator {
	return scope.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Outfits on this day"}).Locator("article")
}

func daysAheadInWeek(today, day time.Time) int {
	n := 0
	for _, d := range pages.WeekGrid(day) {
		if d.After(today) {
			n++
		}
	}
	return n
}

func fillButtonName(days int) string {
	switch days {
	case 0:
		return "Nothing to fill"
	case 1:
		return "Fill 1 empty day"
	default:
		return fmt.Sprintf("Fill %d empty days", days)
	}
}

type calendarTabStop struct {
	section string
	top     float64
}

func (s calendarTabStop) String() string { return fmt.Sprintf("%s@%.0f", s.section, s.top) }

func focusBeforeCalendar(t *testing.T, page playwright.Page) {
	t.Helper()

	_, err := page.Evaluate(`() => {
		const all = [...document.querySelectorAll('a[href], button, input, select, textarea, [tabindex]')]
			.filter(el => el.tabIndex >= 0 && !el.disabled && el.getClientRects().length);
		const calendar = document.getElementById('calendar-page');
		all[all.findIndex(el => calendar.contains(el)) - 1].focus();
	}`)
	require.NoError(t, err)
}

func tabThroughCalendar(t *testing.T, page playwright.Page) []calendarTabStop {
	t.Helper()

	focusBeforeCalendar(t, page)
	_, err := page.Evaluate(`() => { window.lastCalendarTab = -1 }`)
	require.NoError(t, err)
	var stops []calendarTabStop
	for range 150 {
		require.NoError(t, page.Keyboard().Press("Tab"))
		res, err := page.Evaluate(`() => {
			const active = document.activeElement;
			const all = [...document.querySelectorAll('a[href], button, input, select, textarea, [tabindex]')]
				.filter(el => el.tabIndex >= 0 && !el.disabled && el.getClientRects().length);
			const index = all.indexOf(active);
			if (!active.closest('#calendar-page') || index <= window.lastCalendarTab) return null;
			window.lastCalendarTab = index;
			const sections = [['skip', '[data-calendar-skip]'], ['dates', 'nav[aria-label="Week dates"]'], ['editor', '#day-editor'],
				['month', '#calendar-month'], ['plan', '#calendar-plan-ahead'], ['trip', '#calendar-trip-forecast']];
			for (const [section, selector] of sections) {
				const root = active.closest(selector);
				if (root) return { section, top: root.getBoundingClientRect().top + scrollY };
			}
			return { section: 'other', top: active.getBoundingClientRect().top + scrollY };
		}`)
		require.NoError(t, err)
		stop, ok := res.(map[string]any)
		if !ok {
			if len(stops) > 0 {
				return stops
			}
			continue
		}
		top, _ := stop["top"].(float64)
		if n, isInt := stop["top"].(int); isInt {
			top = float64(n)
		}
		stops = append(stops, calendarTabStop{section: fmt.Sprint(stop["section"]), top: top})
	}
	t.Fatalf("tabbing never left the calendar: %v", stops)
	return nil
}

func createCalendarTrip(t *testing.T, page playwright.Page, depart, ret time.Time) {
	t.Helper()

	gotoAndWait(t, page, webappURL+"/trips/new")
	require.NoError(t, page.GetByLabel("Destination").Fill("Porto"))
	require.NoError(t, page.GetByLabel("Departure").Fill(depart.Format(time.DateOnly)))
	require.NoError(t, page.GetByLabel("Return").Fill(ret.Format(time.DateOnly)))
	require.NoError(t, page.Locator("main").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Create trip", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
}
