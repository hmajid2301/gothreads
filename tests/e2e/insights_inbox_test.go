package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/seed"
)

func TestE2EInsightsInboxMarkAllWashed(t *testing.T) {
	t.Parallel()

	page := setupInboxTest(t, "inbox-wash@example.com")
	wash := insightRow(page, "stuck_wash")
	require.NoError(t, expect.Locator(wash).ToContainText("4 things have been in the wash for 6+ days"))

	require.NoError(t, wash.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Mark all washed"}).Click())

	require.NoError(t, expect.Locator(wash).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Marked washed"))

	gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))
	require.NoError(t, expect.Locator(insightRow(page, "stuck_wash")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#insights-cleared")).ToContainText("Cleared this month · 4"))
}

func TestE2EInsightsInboxRowMenu(t *testing.T) {
	t.Parallel()

	page := setupInboxTest(t, "inbox-menu@example.com")
	jeans := insightRow(page, "never_worn").Filter(playwright.LocatorFilterOptions{HasText: "Raw Selvedge Jeans"})
	trainers := insightRow(page, "never_worn").Filter(playwright.LocatorFilterOptions{HasText: "Wheat Air Force 1"})
	toast := page.Locator("#toast-container")

	openInsightRow(t, jeans)
	require.NoError(t, expect.Locator(jeans.Locator("[data-insight-body]")).ToContainText("Raw Selvedge Jeans"))
	require.NoError(t, menuButton(jeans, "Done").Click())
	require.NoError(t, expect.Locator(jeans).ToHaveCount(0))
	require.NoError(t, expect.Locator(toast).ToContainText("Marked done"))
	require.NoError(t, expect.Locator(page.Locator("#insights-lead")).ToContainText("5 things"))

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(jeans).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#insights-lead")).ToContainText("6 things"))

	openInsightRow(t, trainers)
	require.NoError(t, menuButton(trainers, "Snooze a week").Click())
	require.NoError(t, expect.Locator(trainers).ToHaveCount(0))
	require.NoError(t, expect.Locator(toast).ToContainText("Snoozed until"))

	gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))
	require.NoError(t, expect.Locator(jeans).ToBeVisible())
	require.NoError(t, expect.Locator(trainers).ToHaveCount(0))
}

func TestE2EInsightsInboxLogRepair(t *testing.T) {
	t.Parallel()

	page := setupInboxTest(t, "inbox-repair@example.com")
	boots := insightRow(page, "repair_due")
	require.NoError(t, expect.Locator(boots).ToContainText("Resole time for the Dark Brown Chelsea Boots"))
	require.NoError(t, expect.Locator(boots).ToContainText("112 wears since the last resole"))
	require.NoError(t, expect.Locator(insightRow(page, "spend_spike")).ToContainText("£120 on 2 pieces"))

	require.NoError(t, boots.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Log a repair"}).Click())
	form := page.Locator("#repair-modal form")
	require.NoError(t, expect.Locator(form).ToBeVisible())
	require.NoError(t, form.GetByText("Shoe repair").Click())
	require.NoError(t, form.Locator(`input[name="description"]`).Fill("Resole with leather soles"))
	require.NoError(t, form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save"}).Click())

	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Repair logged"))
	require.NoError(t, expect.Locator(insightRow(page, "repair_due")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#insights-cleared")).ToContainText("Logged a repair on the Dark Brown Chelsea Boots"))
}

func TestE2EInsightsInboxChipsAndAsk(t *testing.T) {
	t.Parallel()

	page := setupInboxTest(t, "inbox-chips@example.com")
	chip := func(name string) playwright.Locator {
		return page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Show"}).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: name})
	}

	require.NoError(t, chip("Never worn").Click())

	require.NoError(t, expect.Locator(chip("Never worn")).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(chip("All")).ToHaveAttribute("aria-pressed", "false"))
	require.NoError(t, expect.Locator(insightRow(page, "never_worn")).ToHaveCount(2))
	require.NoError(t, expect.Locator(insightRow(page, "stuck_wash")).ToBeHidden())

	for _, name := range []string{"Raw Selvedge Jeans", "Wheat Air Force 1"} {
		row := insightRow(page, "never_worn").Filter(playwright.LocatorFilterOptions{HasText: name})
		openInsightRow(t, row)
		require.NoError(t, menuButton(row, "Done").Click())
		require.NoError(t, expect.Locator(row).ToHaveCount(0))
	}

	require.NoError(t, expect.Locator(chip("Never worn")).ToHaveCount(0))
	require.NoError(t, expect.Locator(chip("All")).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(insightRow(page, "stuck_wash")).ToBeVisible())

	require.NoError(t, page.Locator("#insights-ask").Fill("What goes with my suit?"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Ask the stylist"}).Click())

	require.NoError(t, page.WaitForURL("**/ask?q=*"))
	require.NoError(t, expect.Locator(page.Locator(`form[x-ref="composer"] input[name="message"]`)).ToHaveValue("What goes with my suit?"))
}

func TestE2EInsightsInboxMobileStrip(t *testing.T) {
	t.Parallel()

	page := setupInboxTest(t, "inbox-mobile@example.com")
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))

	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= innerWidth`)
	require.NoError(t, err)
	require.Equal(t, true, fits)

	stripScrolls, err := page.Locator(`section[aria-label="Your numbers"] dl`).Evaluate(`el => el.scrollWidth > el.clientWidth`, nil)
	require.NoError(t, err)
	require.Equal(t, true, stripScrolls)
}

func TestE2EInsightsInboxEmpty(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("inbox-empty@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))

	gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))

	require.NoError(t, expect.Locator(page.Locator("#insight-cards")).ToBeHidden())
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Worth a look"})).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.GetByText("Log a few wears and this fills up.")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#insight-list")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#insights-ask")).ToBeVisible())
}

func TestE2EInsightsOnePage(t *testing.T) {
	t.Parallel()

	page := setupInboxTest(t, "insights-one-page@example.com")
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/stats?range=30d", webappURL))
	require.Equal(t, fmt.Sprintf("%s/insights?range=30d", webappURL), page.URL())

	numbers := page.Locator(`section[aria-label="Your numbers"]`)
	for _, label := range []string{"Days dressed", "Wardrobe worn", "Cost / wear", "Logging streak", "Avg outfit", "Outfit repeats", "In vs out", "Away"} {
		require.NoError(t, expect.Locator(numbers.GetByText(label, playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)}).First()).ToBeVisible(), label)
	}
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Worth a look"})).ToBeVisible())
	require.NoError(t, expect.Locator(insightRow(page, "stuck_wash")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#top-brands")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#by-weekday")).ToBeVisible())

	tabs := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Time range"})
	require.NoError(t, tabs.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Year"}).Click())
	require.NoError(t, page.WaitForURL("**/insights?range=year"))
	require.NoError(t, expect.Locator(numbers).ToContainText("Your last year"))
	require.NoError(t, expect.Locator(insightRow(page, "stuck_wash")).ToBeVisible())

	last, err := page.Locator("#insights > *").Last().GetAttribute("action")
	require.NoError(t, err)
	require.Equal(t, "/ask", last, "the ask box closes the page")
}

func setupInboxTest(t *testing.T, base string) playwright.Page {
	t.Helper()

	email := uniqueEmail(base)
	page := setupTestWithLogin(t, email)
	user := resolveUser(t, email)
	require.NoError(t, seed.Load(t.Context(), seedPool, seedS3, user.ID))
	require.NoError(t, seed.LoadInbox(t.Context(), seed.LoadInboxInput{Pool: seedPool, Photos: seedS3, UserID: user.ID}))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))
	return page
}

func insightRow(page playwright.Page, rule string) playwright.Locator {
	return page.Locator(fmt.Sprintf(`#insight-list > li[data-rule=%q]`, rule))
}

func openInsightRow(t *testing.T, row playwright.Locator) {
	t.Helper()
	require.NoError(t, row.Locator("summary .text-foreground").First().Click())
	require.NoError(t, expect.Locator(row.Locator("[data-insight-body]")).Not().ToContainText("Loading…"))
}

func menuButton(row playwright.Locator, name string) playwright.Locator {
	return row.GetByRole("group", playwright.LocatorGetByRoleOptions{Name: "Options"}).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
}
