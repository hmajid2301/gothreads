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
	require.NoError(t, expect.Locator(cell).ToContainText("Office Oxford"))
	require.NoError(t, expect.Locator(cell).ToContainText("+1 more"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("Sofa Joggers"))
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
	empty := daysAheadInMonth(today, tomorrow)

	cell := openCalendarDay(t, page, tomorrow)
	pane := dayPanel(page)
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty)))

	tickOutfit(t, pane, "Fill Count Fit")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(cell).ToContainText("Fill Count Fit"))
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty-1)))

	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Fill Count Fit from this day"}).Click())
	require.NoError(t, expect.Locator(cell).Not().ToContainText("Fill Count Fit"))
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty)))
	require.NoError(t, expect.Locator(fill).ToBeEnabled())
	require.NoError(t, expect.Locator(pane.Locator("[data-build-first]")).ToBeVisible())

	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(pane).ToBeHidden())
	require.NoError(t, fill.Click())
	require.NoError(t, expect.Locator(calendarCell(page, tomorrow)).ToContainText("Fill Count Fit"))
	require.NoError(t, expect.Locator(fill).ToHaveAccessibleName(fillButtonName(empty-1)))
}

func TestE2ECalendar_DrawerIsABottomSheetOnPhones(t *testing.T) {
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
	require.NoError(t, expect.Locator(page.Locator(`dialog[aria-labelledby="day-editor-title"]`)).ToBeVisible())
	require.NoError(t, expect.Locator(panel.GetByRole("navigation", playwright.LocatorGetByRoleOptions{Name: "Move between days"})).ToBeHidden())

	layout, err := page.Evaluate(`() => {
		const sheet = document.getElementById('day-editor').parentElement.getBoundingClientRect();
		return { bottom: Math.round(sheet.bottom) === innerHeight, fits: sheet.width <= innerWidth && document.documentElement.scrollWidth <= document.documentElement.clientWidth };
	}`)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"bottom": true, "fits": true}, layout)

	tickOutfit(t, panel, "Phone Panel Fit")
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Phone Panel Fit"))
	require.NoError(t, expect.Locator(cell.Locator("[data-planned-bar]")).ToHaveCount(1))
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
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, month.Format("2006-01")))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Week", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?view=week&date=%s", month.Format(time.DateOnly))))
	cells := page.Locator("#calendar-grid > div[id^='day-']")
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Next week"}).Click())
	next := month.AddDate(0, 0, 7-((int(month.Weekday())+6)%7))
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?view=week&date=%s", next.Format(time.DateOnly))))
	waitForAlpine(t, page)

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
	require.NoError(t, page.Keyboard().Press("Escape"))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Month", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?month=%s", next.Format("2006-01"))))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#day-%s", next.Format(time.DateOnly)))).ToContainText(outfitName))
}

func TestE2ECalendar_OpensOnWeekWithMonthGlance(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-week-default@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Glance Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers", "cap")
	logOutfitsToday(t, page, "Glance Market Run")
	require.NoError(t, page.SetViewportSize(1440, 900))
	today := time.Now().UTC()

	gotoAndWait(t, page, webappURL+"/calendar")
	require.NoError(t, expect.Locator(page.Locator("#calendar-grid > div[id^='day-']")).ToHaveCount(7))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Week", Exact: playwright.Bool(true)})).ToHaveAttribute("aria-current", "page"))
	cell := page.Locator("#day-" + today.Format(time.DateOnly))
	require.NoError(t, expect.Locator(cell).ToContainText("Glance Market Run"))
	for _, slot := range []string{"outer layer", "top", "bottom", "shoes"} {
		require.NoError(t, expect.Locator(cell.Locator(fmt.Sprintf("[data-slot='%s']", slot))).ToBeVisible())
	}
	require.NoError(t, expect.Locator(cell.Locator("[data-extras] img")).ToHaveCount(1))

	glance := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("%s at a glance", today.Format("January"))})
	require.NoError(t, expect.Locator(glance).ToBeVisible())
	open := glance.Locator("a[aria-current='true']")
	require.NoError(t, expect.Locator(open).ToContainText("This week"))
	require.NoError(t, expect.Locator(open.Locator(fmt.Sprintf("[data-glance-piece][title^='%s · ']", today.Format("Mon 2")))).ToHaveCount(1))

	first := glance.Locator("a[data-glance-week]").First()
	href, err := first.GetAttribute("href")
	require.NoError(t, err)
	require.NoError(t, first.Click())
	require.NoError(t, page.WaitForURL("**"+href))
	require.NoError(t, expect.Locator(glance.Locator("a[data-glance-week]").First()).ToHaveAttribute("aria-current", "true"))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Month", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL("**/calendar?month=*"))
	require.NoError(t, expect.Locator(page.Locator("#calendar-grid")).ToBeVisible())
	require.NoError(t, expect.Locator(dayPanel(page)).ToBeHidden())
	require.NoError(t, expect.Locator(glance).ToHaveCount(0))
}

func TestE2ECalendar_WeekDayPickerOnPhones(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-week-picker@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Picker Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	logOutfitsToday(t, page, "Picker Market Run")
	require.NoError(t, page.SetViewportSize(390, 844))
	today := time.Now().UTC()
	other := today.AddDate(0, 0, 1)
	if today.Weekday() == time.Sunday {
		other = today.AddDate(0, 0, -1)
	}

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=week&date=%s", webappURL, today.Format(time.DateOnly)))
	waitForAlpine(t, page)
	todayCell := page.Locator("#day-" + today.Format(time.DateOnly))
	otherCell := page.Locator("#day-" + other.Format(time.DateOnly))
	require.NoError(t, expect.Locator(todayCell).ToBeVisible())
	require.NoError(t, expect.Locator(todayCell.Locator("[data-slot='top']")).ToBeVisible())
	require.NoError(t, expect.Locator(otherCell).ToBeHidden())

	picker := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Pick a day"})
	pick := picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: other.Format("Monday 2 January")})
	require.NoError(t, pick.Click())
	require.NoError(t, expect.Locator(pick).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(otherCell).ToBeVisible())
	require.NoError(t, expect.Locator(todayCell).ToBeHidden())

	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= document.documentElement.clientWidth`)
	require.NoError(t, err)
	assert.Equal(t, true, fits, "the week should fit a phone")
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
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=week&date=%s", webappURL, today.Format(time.DateOnly)))
	cell := page.Locator("#day-" + today.Format(time.DateOnly))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))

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

func TestE2ECalendar_QuietMonthOnMobile(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-quiet-mobile@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	now := time.Now().UTC()
	nextMonth := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, nextMonth.Format("2006-01")))

	cell := page.Locator(fmt.Sprintf("#day-%s", nextMonth.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell.GetByText("＋", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(cell.GetByText("＋ Plan")).ToBeHidden())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fillButtonName(daysAheadInMonth(now, nextMonth))})).ToBeEnabled())
	require.NoError(t, expect.Locator(page.GetByRole("list", playwright.PageGetByRoleOptions{Name: "Calendar key"})).ToContainText("can't wear as planned"))

	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= document.documentElement.clientWidth`)
	require.NoError(t, err)
	assert.Equal(t, true, fits, "month grid should fit a phone")
}

func TestE2ECalendar_WeekColumnsOnDesktop(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-week-columns@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 900))
	nextWeek := time.Now().UTC().AddDate(0, 0, 7)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=week&date=%s", webappURL, nextWeek.Format(time.DateOnly)))
	cells := page.Locator("#calendar-grid > div[id^='day-']")
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))

	result, err := page.Evaluate(`() => {
		const rects = [...document.querySelectorAll("#calendar-grid > div[id^='day-']")].map(c => c.getBoundingClientRect());
		return {
			oneRow: new Set(rects.map(r => Math.round(r.top))).size === 1,
			fitsViewport: rects.every(r => r.right <= innerWidth),
		};
	}`)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, true, layout["oneRow"], "week days should sit side by side: %v", layout)
	assert.Equal(t, true, layout["fitsViewport"], "week columns should fit the viewport: %v", layout)
	require.NoError(t, expect.Locator(page.Locator("#day-"+nextWeek.Format(time.DateOnly))).ToContainText("＋ Plan"))
}

func TestE2ECalendar_DrawerStepsBetweenDaysOnDesktop(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-panel-desktop@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Panel Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	today := time.Now().UTC()
	logOutfitsToday(t, page, "Panel Market Run")
	other := today.AddDate(0, 0, 1)
	if other.Month() != today.Month() {
		other = today.AddDate(0, 0, -1)
	}

	openCalendarDay(t, page, today)
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Panel Market Run"))
	expectDayLit(t, page, today)

	stepTo(t, page, func() error { return page.Keyboard().Press(stepKey(today, other)) }, other)
	require.NoError(t, expect.Locator(panel).ToContainText(other.Format("Monday 2 January")))
	expectDayLit(t, page, other)

	back := panel.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("day, %s", today.Format("Monday 2 January"))})
	stepTo(t, page, func() error { return back.Click() }, today)
	require.NoError(t, expect.Locator(dayEntries(panel)).ToContainText("Panel Market Run"))

	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(panel).ToBeHidden())
	_, err := page.WaitForFunction(`() => getComputedStyle(document.querySelector('[data-calendar-board]')).paddingRight === '0px'`, nil)
	require.NoError(t, err)

	last := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?day=%s", webappURL, last.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(panel).ToContainText(last.Format("Monday 2 January")))
	expectDayLit(t, page, last)
	require.NoError(t, page.Keyboard().Press("ArrowRight"))
	next := last.AddDate(0, 0, 1)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?day=%s", next.Format(time.DateOnly))))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText(next.Format("January 2006")))
	require.NoError(t, expect.Locator(panel).ToContainText(next.Format("Monday 2 January")))
	expectDayLit(t, page, next)
}

func TestE2ECalendar_WeekDrawerCrossesIntoTheNextWeek(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-week-step@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Step Market Run", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	monday := pages.WeekGrid(time.Now().UTC().AddDate(0, 0, 14))[0]
	sunday := monday.AddDate(0, 0, 6)

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=week&day=%s", webappURL, sunday.Format(time.DateOnly)))
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(panel).ToContainText(sunday.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(panel.Locator("[data-build-first]")).ToContainText("Build a new outfit"))
	expectDayLit(t, page, sunday)

	stepTo(t, page, func() error { return page.Keyboard().Press("ArrowLeft") }, sunday.AddDate(0, 0, -1))
	expectDayLit(t, page, sunday.AddDate(0, 0, -1))
	stepTo(t, page, func() error { return page.Keyboard().Press("ArrowRight") }, sunday)

	require.NoError(t, page.Keyboard().Press("ArrowRight"))
	next := sunday.AddDate(0, 0, 1)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?view=week&day=%s", next.Format(time.DateOnly))))
	require.NoError(t, expect.Locator(page.Locator("#calendar-grid > div[id^='day-']").First()).ToHaveAttribute("id", "day-"+next.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(panel).ToContainText(next.Format("Monday 2 January")))
	expectDayLit(t, page, next)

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
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=week&day=%s", webappURL, day.Format(time.DateOnly)))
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

func TestE2ECalendar_TwoOutfitsShowMainAndMore(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-strips@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Strip Market", "bomber", "white-tee", "dark-jeans", "tan-sneakers")
	seedOutfitWithItems(t, email, "Strip Gig", "leather", "grey-tee", "levis", "court", "cap")

	cell := logOutfitsToday(t, page, "Strip Market", "Strip Gig")

	require.NoError(t, expect.Locator(cell).ToContainText("Strip Market"))
	require.NoError(t, expect.Locator(cell).ToContainText("+1 more"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("Strip Gig"))
	require.NoError(t, expect.Locator(cell.Locator("[data-outfit-collage]:visible")).ToHaveCount(1))
	require.NoError(t, expect.Locator(cell.Locator("img:visible")).ToHaveCount(4))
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

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)
	id := dayButtonID(day)
	// htmx binds the button after load and the forecast request re-swaps the grid; a click before both settle is dropped.
	_, err := page.WaitForFunction(`(id) => {
		const btn = document.getElementById(id);
		return !!window.htmx && !!btn && !!btn["htmx-internal-data"] &&
			!document.querySelector(".htmx-request, .htmx-settling, .htmx-swapping");
	}`, id)
	require.NoError(t, err)

	_, err = page.ExpectResponse(fmt.Sprintf("**/calendar/days/%s/edit**", day.Format(time.DateOnly)), func() error {
		return page.Locator("#" + id).Click(playwright.LocatorClickOptions{
			Position: &playwright.Position{X: 8, Y: 8},
		})
	})
	require.NoError(t, err)
	return page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
}

func dayPanel(page playwright.Page) playwright.Locator {
	return page.Locator("#day-editor")
}

func stepTo(t *testing.T, page playwright.Page, step func() error, day time.Time) {
	t.Helper()

	_, err := page.ExpectResponse(fmt.Sprintf("**/calendar/days/%s/edit**", day.Format(time.DateOnly)), step)
	require.NoError(t, err)
	require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(day.Format("Monday 2 January")))
}

func stepKey(from, to time.Time) string {
	if to.Before(from) {
		return "ArrowLeft"
	}
	return "ArrowRight"
}

func expectDayLit(t *testing.T, page playwright.Page, day time.Time) {
	t.Helper()

	_, err := page.WaitForFunction(`(id) => {
		const cell = document.getElementById(id).getBoundingClientRect();
		const spot = document.querySelector('[data-day-spotlight]').getBoundingClientRect();
		const drawer = document.getElementById('day-editor').parentElement.getBoundingClientRect();
		return spot.left <= cell.left && spot.right >= cell.right && spot.top <= cell.top && spot.bottom >= cell.bottom &&
			cell.right < drawer.left && cell.top >= 0 && cell.bottom <= innerHeight;
	}`, "day-"+day.Format(time.DateOnly))
	require.NoError(t, err)
}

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

func daysAheadInMonth(today, month time.Time) int {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1)
	start := time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, time.UTC)
	if first.After(start) {
		start = first
	}
	if start.After(last) {
		return 0
	}
	return int(last.Sub(start).Hours()/24) + 1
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
