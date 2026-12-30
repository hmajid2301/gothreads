package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemRepairs_AwayAndCollect(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("repairs-away@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "office")
	require.NoError(t, page.SetViewportSize(1440, 1000))
	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	today := pinNow(t, page).Truncate(24 * time.Hour)
	tomorrow, due := today.AddDate(0, 0, 1), today.AddDate(0, 0, 5)
	suit := "Navy Check Suit"
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+"/outfits")
	outfitHref, err := page.Locator("a[href^='/outfits/']:has-text('Office Tuesday')").First().GetAttribute("href")
	require.NoError(t, err)
	resp, err := page.Request().Put(fmt.Sprintf("%s/calendar/days/%s", webappURL, tomorrow.Format(time.DateOnly)), playwright.APIRequestContextPutOptions{
		Data: map[string]string{"outfit_id": strings.TrimPrefix(outfitHref, "/outfits/")},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	suitHref := itemHref(t, page, suit)
	openRepairsTab(t, page, suitHref)
	modal := openRepairModal(t, page, "It's away now")
	require.NoError(t, modal.GetByText("Tailoring / alteration").Click())
	require.NoError(t, modal.Locator(`input[name="description"]`).Fill("Take in the waist"))
	require.NoError(t, modal.Locator(`input[name="done_by"]`).Fill("Tailor Joe"))
	require.NoError(t, modal.Locator(`input[name="due_on"]`).Fill(due.Format(time.DateOnly)))
	require.NoError(t, modal.Locator(`input[name="due_on"]`).DispatchEvent("change", nil))
	affected := modal.Locator("[data-affected-days]")
	require.NoError(t, expect.Locator(affected).ToContainText("Nothing is removed"))
	require.NoError(t, expect.Locator(affected.Locator("a")).ToHaveCount(1))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair logged"))
	require.NoError(t, expect.Locator(page.Locator("#item-status")).ToContainText("At repair"))

	gotoAndWait(t, page, webappURL+"/wardrobe?repair=1")
	grid := page.Locator("#wardrobe-grid")
	require.NoError(t, expect.Locator(grid.Locator("a")).ToHaveCount(1))
	require.NoError(t, expect.Locator(wardrobeCard(page, suit)).ToContainText("at repair"))

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, tomorrow.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(calendarCell(page, tomorrow)).ToContainText(fmt.Sprintf("1 problem with this plan: %s at repair", suit)))

	gotoAndWait(t, page, webappURL+"/outfits/new")
	waitForAlpine(t, page)
	openBuilderSlot(t, page, "Outerwear")
	picker := builderPickerItem(page, "Outerwear", suit)
	require.NoError(t, expect.Locator(picker.Locator("[data-builder-at-repair]")).ToHaveText("At repair"))
	require.NoError(t, expect.Locator(picker.Locator("img.opacity-50")).ToHaveCount(1))
	require.NoError(t, picker.Click())
	require.NoError(t, expect.Locator(builderSlot(page, "Outerwear")).ToContainText(suit))

	filled := map[string]bool{}
	for i := 2; i <= 5; i++ {
		day := today.AddDate(0, 0, i)
		week := day.AddDate(0, 0, -((int(day.Weekday())+6)%7)).Format(time.DateOnly)
		if filled[week] {
			continue
		}
		filled[week] = true
		gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, week))
		_, err = page.ExpectResponse("**/calendar/fill**", func() error {
			return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: regexp.MustCompile(`^Fill \d+ empty days?$`)}).Click()
		})
		require.NoErrorf(t, err, "fill the week of %s", week)
	}
	for i := 2; i <= 5; i++ {
		day := today.AddDate(0, 0, i)
		gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, day.Format(time.DateOnly)))
		require.NoErrorf(t, expect.Locator(calendarCell(page, day)).Not().ToContainText("Office Tuesday"), "day +%d was filled while the suit is away", i)
	}

	openRepairsTab(t, page, suitHref)
	require.NoError(t, page.Locator("[data-repair]").First().GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Edit"}).Click())
	modal = page.Locator("#repair-modal form")
	require.NoError(t, expect.Locator(modal).ToBeVisible())
	require.NoError(t, modal.Locator(`input[name="dropped_on"]`).Fill(today.AddDate(0, 0, -7).Format(time.DateOnly)))
	require.NoError(t, modal.Locator(`input[name="due_on"]`).Fill(today.AddDate(0, 0, -1).Format(time.DateOnly)))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair updated"))
	require.NoError(t, expect.Locator(page.Locator("#item-status")).ToContainText("Overdue"))

	gotoAndWait(t, page, webappURL+"/")
	needs := page.Locator("#needs-you")
	require.NoError(t, expect.Locator(needs).ToContainText(fmt.Sprintf("Collect the %s from Tailor Joe", suit)))
	require.NoError(t, expect.Locator(needs).ToContainText("1 day late"))
	require.NoError(t, needs.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Collected"}).Click())
	collect := page.Locator("form[data-repair-collect]")
	require.NoError(t, expect.Locator(collect).ToBeVisible())
	require.NoError(t, collect.Locator(`input[name="cost"]`).Fill("25"))
	require.NoError(t, collect.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Collected"))

	gotoAndWait(t, page, webappURL+"/")
	require.NoError(t, expect.Locator(page.GetByText(fmt.Sprintf("Collect the %s", suit))).ToHaveCount(0))
	gotoAndWait(t, page, webappURL+suitHref)
	require.NoError(t, expect.Locator(page.Locator("#item-status")).Not().ToContainText("At repair"))
	gotoAndWait(t, page, webappURL+"/repairs?show=done")
	require.NoError(t, expect.Locator(page.Locator("[data-repair-row]")).ToContainText(suit))

	gotoAndWait(t, page, webappURL+"/insights?range=30d")
	card := page.Locator("#repairs-insight")
	require.NoError(t, expect.Locator(card).ToContainText("1 repair"))
	require.NoError(t, expect.Locator(card).ToContainText("£25"))
}

func TestE2EItemRepairs_DoneWithPhotos(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("repairs-done@example.com")
	page := setupTestWithLogin(t, email)
	seedItem(t, email, "boots")
	require.NoError(t, page.SetViewportSize(1440, 1000))
	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	toast := page.Locator("#toast-container")
	boots := "Brown Work Boots"

	href := itemHref(t, page, boots)
	openRepairsTab(t, page, href)
	modal := openRepairModal(t, page, "Already done")
	require.NoError(t, modal.GetByText("Care", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, modal.Locator(`input[name="description"]`).Fill("Wax and polish"))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Me", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(modal.Locator(`input[name="done_by"]`)).ToHaveValue("Me"))
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair logged"))
	require.NoError(t, expect.Locator(page.Locator("#item-status")).Not().ToContainText("At repair"))

	card := page.Locator("[data-repair]").First()
	require.NoError(t, expect.Locator(card).ToContainText("Wax and polish"))
	require.NoError(t, expect.Locator(card).ToContainText("Me"))
	for i, stage := range []string{"before", "after", "after", "after"} {
		selector := fmt.Sprintf(`[data-repair-photo-upload="%s"]`, stage)
		upload := page.Locator("[data-repair]").First().Locator(selector)
		_, err := page.WaitForFunction(fmt.Sprintf(`() => document.querySelector('%s')?.["htmx-internal-data"]?.initHash`, selector), nil)
		require.NoError(t, err)
		require.NoError(t, upload.Locator(`input[type="file"]`).SetInputFiles([]playwright.InputFile{
			{Name: fmt.Sprintf("repair-%d.png", i), MimeType: "image/png", Buffer: testUploadPNGBytes()},
		}))
		require.NoError(t, expect.Locator(page.Locator("[data-repair]").First().Locator(`ul[aria-label="Repair photos"] img`)).ToHaveCount(i+1))
	}
	card = page.Locator("[data-repair]").First()
	require.NoError(t, expect.Locator(card.GetByAltText("Before photo")).ToHaveCount(1))
	require.NoError(t, expect.Locator(card.Locator("[data-repair-photo-upload]")).ToHaveCount(0))

	repairID, err := card.GetAttribute("data-repair")
	require.NoError(t, err)
	resp, err := page.Request().Post(fmt.Sprintf("%s/repairs/%s/photos", webappURL, repairID), playwright.APIRequestContextPostOptions{
		Multipart: map[string]any{
			"stage": "after",
			"image": playwright.InputFile{Name: "fifth.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 400, resp.Status())

	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Delete Before photo"}).Click())
	require.NoError(t, expect.Locator(page.Locator("[data-repair]").First().Locator(`ul[aria-label="Repair photos"] img`)).ToHaveCount(3))

	require.NoError(t, page.Locator("[data-repair]").First().GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Delete", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Repair deleted"))
	require.NoError(t, expect.Locator(page.Locator("[data-repair]")).ToHaveCount(0))
}

func openRepairsTab(t *testing.T, page playwright.Page, itemHref string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s%s#care-repairs", webappURL, itemHref))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "It's away now"})).ToBeVisible())
}

func openRepairModal(t *testing.T, page playwright.Page, button string) playwright.Locator {
	t.Helper()

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: button, Exact: playwright.Bool(true)}).Click())
	form := page.Locator("form[data-repair-form]")
	require.NoError(t, expect.Locator(form).ToBeVisible())
	return form
}

func calendarCell(page playwright.Page, day time.Time) playwright.Locator {
	return page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
}
