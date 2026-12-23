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

func TestE2ECalendar_PaneLogsSeveralOutfits(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-pane@example.com"))
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	itemName := "Pane Shirt " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createItemViaAPI(t, page, "Pane Joggers "+suffix, "Bottoms")
	createOutfitViaUI(t, page, "Office Oxford", itemName)
	createOutfitViaUI(t, page, "Sofa Joggers", "Pane Joggers "+suffix)

	day := time.Now().UTC().AddDate(0, 0, -1)
	cell := openCalendarDay(t, page, day)
	pane := page.Locator("#day-pane-content")
	require.NoError(t, expect.Locator(pane).ToContainText(day.Format("Monday 2 January")))
	require.NoError(t, expect.Locator(pane).ToContainText("Nothing on this day yet"))

	tickOutfit(t, pane, "Office Oxford")
	tickOutfit(t, pane, "Sofa Joggers")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (2)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged 2 outfits as worn"))
	require.NoError(t, expect.Locator(cell).ToContainText("Office Oxford"))
	require.NoError(t, expect.Locator(cell).ToContainText("Sofa Joggers"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("+1"))
	require.NoError(t, expect.Locator(pane.Locator(`li[data-name="Office Oxford"]`)).ToHaveCount(0))
	require.NoError(t, expectWearCount(t, page, itemName, "1×"))

	cell = openCalendarDay(t, page, day)
	entry := pane.Locator("article").Filter(playwright.LocatorFilterOptions{HasText: "Sofa Joggers"})
	require.NoError(t, entry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "+ occasion (optional)"}).Click())
	newOccasion := entry.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "New occasion"})
	require.NoError(t, newOccasion.Fill("Gaming night"))
	require.NoError(t, newOccasion.Press("Enter"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Added Gaming night"))
	require.NoError(t, expect.Locator(cell).ToContainText("Gaming night"))

	office := pane.Locator("article").Filter(playwright.LocatorFilterOptions{HasText: "Office Oxford"})
	require.NoError(t, office.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Office Oxford from this day"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Outfit removed"))
	require.NoError(t, expect.Locator(cell).Not().ToContainText("Office Oxford"))
	require.NoError(t, expect.Locator(cell).ToContainText("Sofa Joggers"))
	require.NoError(t, expectWearCount(t, page, itemName, "0×"))
}

func TestE2ECalendar_PlanFutureDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-plan@example.com"))
	itemName := "Plan Test Shirt " + uuid.Must(uuid.NewV7()).String()[:8]
	outfitName := "Holiday Fit"
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()+2, 15, 0, 0, 0, 0, time.UTC)
	cell := openCalendarDay(t, page, day)
	pane := page.Locator("#day-pane-content")
	require.NoError(t, expect.Locator(pane).ToContainText("Upcoming"))
	require.NoError(t, expect.Locator(pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)})).ToBeDisabled())

	tickOutfit(t, pane, outfitName)
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned "+outfitName))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(pane).ToContainText("Planned"))
	require.NoError(t, expect.Locator(pane).Not().ToContainText("Mark worn"))

	require.NoError(t, cell.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: outfitName}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]{36}$`)))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText(outfitName))
	require.NoError(t, expectWearCount(t, page, itemName, "0×"))
}

func TestE2ECalendar_TomorrowIsPlanned(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-tomorrow@example.com"))
	itemName := "Tomorrow Shirt " + uuid.Must(uuid.NewV7()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, "Tomorrow Fit", itemName)

	cell := openCalendarDay(t, page, time.Now().AddDate(0, 0, 1))
	pane := page.Locator("#day-pane-content")
	tickOutfit(t, pane, "Tomorrow Fit")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned Tomorrow Fit"))
	require.NoError(t, expect.Locator(cell).ToContainText("Tomorrow Fit"))
	require.NoError(t, expectWearCount(t, page, itemName, "0×"))
}

func TestE2ECalendar_DrawerOnSmallScreens(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-drawer@example.com"))
	itemName := "Drawer Shirt " + uuid.Must(uuid.NewV7()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, "Drawer Fit", itemName)
	require.NoError(t, page.SetViewportSize(390, 844))

	day := time.Now().UTC().AddDate(0, 0, 3)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#day-pane-content")).ToBeHidden())

	launcher := page.Locator(fmt.Sprintf("#%s", dayButtonID(day)))
	dialog := page.GetByRole("dialog")
	require.NoError(t, launcher.Press("Enter"))
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	require.NoError(t, expect.Locator(dialog).ToContainText(day.Format("Monday 2 January")))
	tickOutfit(t, dialog, "Drawer Fit")
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dialog.Locator("article")).ToContainText("Drawer Fit"))
	require.NoError(t, expect.Locator(dialog).ToBeVisible())

	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToBeFocused())
}

func TestE2ECalendar_HomeChangeOutfitUsesPane(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-home@example.com"))
	itemName := "Home Shirt " + uuid.Must(uuid.NewV7()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, "Linen Layers", itemName)
	createOutfitViaUI(t, page, "Linen Weekend", itemName)

	openCalendarDay(t, page, time.Now().UTC())
	pane := page.Locator("#day-pane-content")
	tickOutfit(t, pane, "Linen Layers")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(pane.Locator("article")).ToHaveCount(1))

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
	require.NoError(t, expect.Locator(dialog.Locator("article")).ToHaveCount(2))
}

func TestE2ECalendar_WeekView(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-week@example.com"))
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

	require.NoError(t, page.Locator("#"+dayButtonID(next)).Click())
	pane := page.Locator("#day-pane-content")
	require.NoError(t, expect.Locator(pane).ToContainText(next.Format("Monday 2 January")))
	tickOutfit(t, pane, outfitName)
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan (1)", Exact: playwright.Bool(true)}).Click())

	cell := page.Locator(fmt.Sprintf("#day-%s", next.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Month", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?month=%s", next.Format("2006-01"))))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#day-%s", next.Format(time.DateOnly)))).ToContainText(outfitName))
}

func openCalendarDay(t *testing.T, page playwright.Page, day time.Time) playwright.Locator {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)
	_, err := page.ExpectResponse(fmt.Sprintf("**/calendar/days/%s/edit**", day.Format(time.DateOnly)), func() error {
		return page.Locator("#" + dayButtonID(day)).Click(playwright.LocatorClickOptions{
			Position: &playwright.Position{X: 8, Y: 8},
		})
	})
	require.NoError(t, err)
	return page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
}

func dayButtonID(day time.Time) string {
	return fmt.Sprintf("day-edit-%s", day.Format(time.DateOnly))
}

func tickOutfit(t *testing.T, scope playwright.Locator, name string) {
	t.Helper()

	require.NoError(t, scope.Locator(fmt.Sprintf(`li[data-name=%q] button`, name)).Click())
}

func expectWearCount(t *testing.T, page playwright.Page, itemName, want string) error {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	return expect.Locator(page.Locator("#wear-count")).ToHaveText(want)
}
