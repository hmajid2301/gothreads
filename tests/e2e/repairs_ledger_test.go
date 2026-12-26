package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ERepairsLedger(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("repairs-ledger@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "office")
	require.NoError(t, page.SetViewportSize(1440, 1000))
	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	today := time.Now().UTC().Truncate(24 * time.Hour)
	tomorrow := today.AddDate(0, 0, 1)
	suit := "Navy Check Suit"
	toast := page.Locator("#toast-container")
	saveButton := playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}

	gotoAndWait(t, page, webappURL+"/outfits")
	outfitHref, err := page.Locator("a[href^='/outfits/']:has-text('Office Tuesday')").First().GetAttribute("href")
	require.NoError(t, err)
	resp, err := page.Request().Put(fmt.Sprintf("%s/calendar/days/%s", webappURL, tomorrow.Format(time.DateOnly)), playwright.APIRequestContextPutOptions{
		Data: map[string]string{"outfit_id": strings.TrimPrefix(outfitHref, "/outfits/")},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	gotoAndWait(t, page, webappURL+"/repairs")
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("[data-page-header]")).ToContainText("Nothing away"))
	require.NoError(t, expect.Locator(page.GetByText("Everything's home")).ToBeVisible())

	require.NoError(t, page.Locator(`[data-log-repair="empty"]`).Click())
	picker := page.Locator("form[data-repair-item-picker]")
	require.NoError(t, expect.Locator(picker).ToBeVisible())
	_, err = picker.Locator(`select[name="item"]`).SelectOption(playwright.SelectOptionValues{Labels: &[]string{suit}})
	require.NoError(t, err)
	require.NoError(t, picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Next"}).Click())
	form := page.Locator("form[data-repair-form]")
	require.NoError(t, expect.Locator(form.Locator("[data-repair-form-item]")).ToHaveText(suit))
	require.NoError(t, form.GetByText("Tailoring / alteration").Click())
	require.NoError(t, form.Locator(`input[name="description"]`).Fill("Take in the waist"))
	require.NoError(t, form.Locator(`input[name="done_by"]`).Fill("Tailor Joe"))
	require.NoError(t, form.Locator(`input[name="due_on"]`).Fill(today.AddDate(0, 0, 5).Format(time.DateOnly)))
	require.NoError(t, form.GetByRole("button", saveButton).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair logged"))

	away := page.Locator("#repairs-away [data-repair-row]")
	require.NoError(t, expect.Locator(away).ToHaveCount(1))
	require.NoError(t, expect.Locator(away).ToContainText(suit))
	require.NoError(t, expect.Locator(away).ToContainText("back in 5 days"))
	require.NoError(t, expect.Locator(away).ToContainText("Tailor Joe · dropped"))
	require.NoError(t, expect.Locator(away.Locator("[data-repair-conflict]")).ToContainText(fmt.Sprintf("Planned for %s on your calendar", tomorrow.Format("Mon 2 Jan"))))
	require.NoError(t, expect.Locator(page.Locator("[data-page-header]")).ToContainText("1 away"))

	waitForAlpine(t, page)
	require.NoError(t, away.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("More actions for %s", suit)}).Click())
	require.NoError(t, away.GetByRole("menuitem", playwright.LocatorGetByRoleOptions{Name: "Edit"}).Click())
	require.NoError(t, expect.Locator(form).ToBeVisible())
	require.NoError(t, form.Locator(`input[name="dropped_on"]`).Fill(today.AddDate(0, 0, -7).Format(time.DateOnly)))
	require.NoError(t, form.Locator(`input[name="due_on"]`).Fill(today.AddDate(0, 0, -2).Format(time.DateOnly)))
	require.NoError(t, form.GetByRole("button", saveButton).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair updated"))
	overdue := page.Locator("#repairs-overdue [data-repair-row]")
	require.NoError(t, expect.Locator(overdue).ToContainText("2 days late"))
	require.NoError(t, expect.Locator(page.Locator("[data-page-header]")).ToContainText("1 away · 1 overdue"))

	require.NoError(t, page.SetViewportSize(390, 844))
	name, err := overdue.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: suit}).BoundingBox()
	require.NoError(t, err)
	collected := overdue.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Collected"})
	button, err := collected.BoundingBox()
	require.NoError(t, err)
	require.Greater(t, button.Y, name.Y+name.Height, "buttons sit on their own line on mobile")
	require.NoError(t, page.SetViewportSize(1440, 1000))

	waitForAlpine(t, page)
	require.NoError(t, collected.Click())
	collect := page.Locator("form[data-repair-collect]")
	require.NoError(t, expect.Locator(collect).ToBeVisible())
	require.NoError(t, collect.Locator(`input[name="cost"]`).Fill("45"))
	require.NoError(t, collect.GetByRole("button", saveButton).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Collected"))
	require.NoError(t, expect.Locator(page.GetByText("Everything's home")).ToBeVisible())

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "See 1 done"}).Click())
	require.NoError(t, page.WaitForURL("**/repairs?show=done"))
	done := page.Locator("[data-repair-row]")
	require.NoError(t, expect.Locator(done).ToContainText("Tailor Joe · dropped"))
	require.NoError(t, expect.Locator(done).ToContainText("£45"))

	waitForAlpine(t, page)
	require.NoError(t, done.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("More actions for %s", suit)}).Click())
	require.NoError(t, done.GetByRole("menuitem", playwright.LocatorGetByRoleOptions{Name: "Delete"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair deleted"))
	require.NoError(t, expect.Locator(page.GetByText("Nothing collected yet")).ToBeVisible())
}
