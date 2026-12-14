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
	require.NoError(t, expect.Locator(editor).ToContainText("Outfit planned"))
	_, err := editor.Locator("select[name='outfit_id']").SelectOption(playwright.SelectOptionValues{Labels: &[]string{outfitName}})
	require.NoError(t, err)
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())

	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned " + outfitName))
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
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("0 times"))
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
	_, err := editor.Locator("select[name='outfit_id']").SelectOption(playwright.SelectOptionValues{Labels: &[]string{outfitName}})
	require.NoError(t, err)
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", outfitName)))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("1 time"))

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator(cellID+" button").Click())
	require.NoError(t, page.Locator("#day-editor button:has-text('Clear')").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Day cleared"))
	require.NoError(t, expect.Locator(page.Locator(cellID)).Not().ToContainText(outfitName))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("0 times"))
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
	_, err := editor.Locator("select[name='outfit_id']").SelectOption(playwright.SelectOptionValues{Labels: &[]string{outfitName}})
	require.NoError(t, err)
	require.NoError(t, editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())

	cell := page.Locator(cellID)
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cell).ToHaveClass(regexp.MustCompile(`md:min-h-40`)))
	require.NoError(t, expect.Locator(cells).ToHaveCount(7))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Month", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/calendar?month=%s", next.Format("2006-01"))))
	require.NoError(t, expect.Locator(page.Locator(cellID)).ToContainText(outfitName))
}
