package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemHistoryWearGridKeyboardAndMonths(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("wear-grid@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	name := fmt.Sprintf("Brown Work Boots %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Shoes")
	href := itemHref(t, page, name)
	logWears(t, page, href, 2)

	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=history", webappURL, href))
	waitForAlpine(t, page)
	grid := page.GetByRole("grid")
	today := grid.Locator(`[role="gridcell"] [aria-current="date"]`)
	weekAgo := grid.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: gridDayLabel(-7)})
	require.NoError(t, expect.Locator(today).ToHaveAttribute("tabindex", "0"))
	require.NoError(t, expect.Locator(grid.Locator(`[tabindex="0"]`)).ToHaveCount(1))

	require.NoError(t, today.Focus())
	require.NoError(t, page.Keyboard().Press("ArrowLeft"))

	require.NoError(t, expect.Locator(weekAgo).ToBeFocused())
	require.NoError(t, expect.Locator(weekAgo).ToHaveAttribute("tabindex", "0"))
	require.NoError(t, expect.Locator(today).ToHaveAttribute("tabindex", "-1"))

	require.NoError(t, page.Keyboard().Press("ArrowRight"))
	require.NoError(t, expect.Locator(today).ToBeFocused())
	require.NoError(t, page.Keyboard().Press("Enter"))

	require.NoError(t, expect.Locator(grid.Locator(`[role="gridcell"]:has([aria-current="date"])`)).ToHaveAttribute("aria-selected", "true"))
	detail := page.Locator("#wear-grid [aria-live='polite']")
	require.NoError(t, expect.Locator(detail).ToContainText(fmt.Sprintf("%s · Worn", utcDay(0).Format("Mon 2 Jan"))))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`\?tab=history$`)))

	month := utcDay(0)
	months := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("%d by month", month.Year())})
	monthButton := months.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(fmt.Sprintf(`^%s, `, month.Format("January")))})
	require.NoError(t, monthButton.Click())

	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(fmt.Sprintf(`\?tab=history&month=%s$`, month.Format("2006-01")))))
	require.NoError(t, expect.Locator(page.GetByRole("grid")).ToHaveAccessibleName(month.Format("January 2006")))
	require.NoError(t, expect.Locator(monthButton).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(monthButton).ToBeFocused())
	require.NoError(t, expect.Locator(page.Locator("#wear-grid")).ToHaveCount(1))

	require.NoError(t, page.GetByRole("grid").Locator(`[aria-current="date"]`).Click())
	require.NoError(t, detail.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Open day →"}).Locator("visible=true").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/calendar\?date=`)))

	_, err := page.GoBack()
	require.NoError(t, err)

	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(fmt.Sprintf(`month=%s$`, month.Format("2006-01")))))
	require.NoError(t, expect.Locator(page.GetByRole("grid")).ToHaveAccessibleName(month.Format("January 2006")))
	require.NoError(t, expect.Locator(page.Locator("#wear-grid")).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.GetByRole("grid").Locator(`[tabindex="0"]`)).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator(`#wear-grid [aria-pressed="true"]`)).ToHaveCount(1))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Back to recent weeks"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`\?tab=history$`)))
	require.NoError(t, expect.Locator(page.GetByRole("grid")).ToHaveAccessibleName("Last 12 weeks"))
	require.NoError(t, expect.Locator(page.GetByRole("grid").Locator(`[tabindex="0"]`)).ToBeFocused())
}

func TestE2EItemHistoryWearGridFitsPhone(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("wear-grid-phone@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	name := fmt.Sprintf("Navy Chore Coat %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Outerwear")
	href := itemHref(t, page, name)
	logWears(t, page, href, 1)

	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=history", webappURL, href))
	waitForAlpine(t, page)
	monday := page.GetByRole("row").Filter(playwright.LocatorFilterOptions{Has: page.GetByRole("rowheader", playwright.PageGetByRoleOptions{Name: "Mon"})})

	require.NoError(t, expect.Locator(page.GetByRole("grid")).ToHaveAccessibleName("Last 8 weeks"))
	require.NoError(t, expect.Locator(monday.Locator(`[role="gridcell"]:visible`)).ToHaveCount(8))
	overflow, err := page.Evaluate(`() => document.documentElement.scrollWidth - document.documentElement.clientWidth`)
	require.NoError(t, err)
	require.Equal(t, 0, overflow)
}

func gridDayLabel(offset int) *regexp.Regexp {
	day, layout := utcDay(offset), "Mon 2 Jan"
	if day.Year() != utcDay(0).Year() {
		layout = "Mon 2 Jan 2006"
	}
	return regexp.MustCompile(fmt.Sprintf(`^%s,`, regexp.QuoteMeta(day.Format(layout))))
}
