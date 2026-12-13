package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ETripManualPlanning(t *testing.T) {
	owner := setupTestWithLogin(t, "trip-owner@example.com")
	other := setupSecondUser(t, "trip-other@example.com")
	for name, category := range map[string]string{"Linen shirt": "Tops", "Trainers": "Shoes", "Loafers": "Shoes", "Sandals": "Shoes"} {
		createItemViaAPI(t, owner, name, category)
	}
	createItemViaAPI(t, other, "Private blue shirt", "Tops")
	createOutfitViaUI(t, owner, "Dinner", "Linen shirt")

	button := func(loc playwright.Locator, name string) playwright.Locator {
		return loc.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	link := func(loc playwright.Locator, name string) playwright.Locator {
		return loc.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	selectLabel := func(loc playwright.Locator, label string) {
		_, err := loc.SelectOption(playwright.SelectOptionValues{Labels: &[]string{label}})
		require.NoError(t, err)
	}
	main := owner.Locator("main")
	gotoAndWait(t, owner, webappURL+"/wardrobe")
	require.NoError(t, link(owner.Locator("header nav"), "Trips").Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(webappURL+"/trips"))
	require.NoError(t, main.GetByLabel("Destination").Fill("Lisbon"))
	require.NoError(t, main.GetByLabel("Departure").Fill("2027-06-12"))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-15"))
	require.NoError(t, button(main, "Create trip").Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	tripURL := owner.URL()
	day := func(date string) playwright.Locator { return owner.Locator("#trip-day-2027-06-" + date) }
	packing := owner.Locator("#trip-packing")
	require.NoError(t, link(day("13"), "Add look").Click())
	selectLabel(main.GetByLabel("Saved outfit"), "Dinner")
	require.NoError(t, button(main, "Copy outfit").Click())
	require.NoError(t, expect.Locator(day("13")).ToContainText("Dinner"))
	require.NoError(t, link(day("13"), "Edit look").Click())
	require.NoError(t, expect.Locator(day("13").GetByLabel("Linen shirt")).ToBeChecked())
	require.NoError(t, expect.Locator(day("13").GetByLabel("Private blue shirt")).ToHaveCount(0))
	require.NoError(t, day("13").GetByLabel("Loafers").Check())
	require.NoError(t, button(main, "Save look").Click())
	require.NoError(t, expect.Locator(link(day("13"), "Edit look")).ToBeVisible())
	require.NoError(t, expect.Locator(day("13")).ToContainText("Loafers"))

	selectLabel(day("13").GetByLabel("Move to"), "Mon, 14 Jun")
	require.NoError(t, day("13").GetByLabel("Move to").Press("Tab"))
	require.NoError(t, button(day("13"), "Move look").Press("Enter"))
	require.NoError(t, expect.Locator(day("14")).ToContainText("Dinner"))
	require.NoError(t, expect.Locator(day("13")).ToContainText("No look planned"))

	// Exercise an ordinary HTML form submission after the enhanced look and move forms.
	selectLabel(packing.GetByLabel("Extra item"), "Trainers")
	_, err := owner.Evaluate(`() => HTMLFormElement.prototype.submit.call(document.querySelector('#trip-extra-form'))`)
	require.NoError(t, err)
	require.NoError(t, expect.Page(owner).ToHaveURL(tripURL))
	require.NoError(t, expect.Locator(packing).ToContainText("2 / 2"))
	trainers := packing.GetByRole("listitem").Filter(playwright.LocatorFilterOptions{HasText: "Trainers"})
	require.NoError(t, button(trainers, "Wear on departure").Click())
	require.NoError(t, expect.Locator(packing).ToContainText("1 worn + 1 to pack"))
	packed := packing.GetByLabel("Packed Loafers")
	require.NoError(t, packed.Check())
	require.NoError(t, expect.Locator(packing).ToContainText("1 / 2 packed"))
	selectLabel(packing.GetByLabel("Extra item"), "Sandals")
	require.NoError(t, button(packing, "Add extra").Click())
	require.NoError(t, expect.Locator(packing).ToContainText("3 / 2"))
	require.NoError(t, expect.Locator(packing).ToContainText("Over shoe limit"))

	gotoAndWait(t, owner, tripURL)
	require.NoError(t, expect.Locator(day("12")).ToBeVisible())
	require.NoError(t, expect.Locator(day("15")).ToBeVisible())
	require.NoError(t, expect.Locator(day("14")).ToContainText("Dinner"))
	require.NoError(t, expect.Locator(packed).ToBeChecked())
	require.NoError(t, expect.Locator(packing).ToContainText("3 / 2"))
	besideDays, err := owner.Evaluate(`() => document.querySelector('#trip-packing').getBoundingClientRect().left > document.querySelector('#trip-day-2027-06-12').getBoundingClientRect().right`)
	require.NoError(t, err)
	require.Equal(t, true, besideDays)
	require.NoError(t, owner.SetViewportSize(375, 812))
	require.NoError(t, owner.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open menu"}).Click())
	drawer := owner.Locator("#mobile-nav nav")
	require.NoError(t, expect.Locator(link(drawer, "Trips")).ToHaveAttribute("aria-current", "page"))
	require.NoError(t, button(drawer, "Close menu").Click())
	jump := link(main, "Go to packing checklist")
	require.NoError(t, jump.Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(tripURL+"#trip-packing"))
	require.NoError(t, expect.Locator(packing.GetByRole("heading")).ToBeInViewport())
	noOverflow, err := owner.Evaluate(`() => document.documentElement.scrollWidth === document.documentElement.clientWidth && [...document.querySelectorAll('main section, main input, main select, main button')].every(el => el.getBoundingClientRect().right <= innerWidth)`)
	require.NoError(t, err)
	require.Equal(t, true, noOverflow)

	resp, err := other.Goto(tripURL)
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	status, err := other.Evaluate(fmt.Sprintf(`async () => (await fetch(%q, {method: 'POST', body: new URLSearchParams({confirm_delete: 'yes'})})).status`, tripURL+"/delete"))
	require.NoError(t, err)
	require.InDelta(t, 404, status, 0)

	require.NoError(t, owner.SetViewportSize(1280, 800))
	gotoAndWait(t, owner, webappURL+"/sharing")
	require.NoError(t, owner.Locator("button:has-text('Create link')").Click())
	shareInput := owner.GetByLabel("Share link")
	require.NoError(t, expect.Locator(shareInput).ToHaveCount(1))
	shareURL, err := shareInput.InputValue()
	require.NoError(t, err)
	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	require.NoError(t, expect.Locator(viewer.Locator(`a[href='/trips']`)).ToHaveCount(0))
	resp, err = viewer.Goto(strings.TrimSuffix(viewer.URL(), "/wardrobe") + "/trips")
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	gotoAndWait(t, viewer, tripURL)
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/login(?:\?|$)`)))

	gotoAndWait(t, owner, tripURL)
	require.NoError(t, main.GetByText("Trip settings", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Press("Enter"))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-11"))
	require.NoError(t, button(main, "Save settings").Click())
	require.NoError(t, expect.Locator(main).ToContainText("between 1 and 14 days"))
	require.NoError(t, expect.Locator(main.GetByLabel("Return")).ToHaveValue("2027-06-11"))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-13"))
	require.NoError(t, button(main, "Save settings").Click())
	require.NoError(t, expect.Locator(button(main, "Confirm dropping looks")).ToBeVisible())
	require.NoError(t, expect.Locator(day("14")).ToContainText("Dinner"))
	require.NoError(t, button(main, "Confirm dropping looks").Click())
	require.NoError(t, expect.Locator(day("14")).ToHaveCount(0))
	require.NoError(t, expect.Locator(packing).Not().ToContainText("Over shoe limit"))
	require.NoError(t, main.GetByText("Trip settings", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, button(main, "Delete trip…").Click())
	require.NoError(t, expect.Locator(button(main, "Confirm delete trip")).ToBeVisible())
	require.NoError(t, expect.Locator(day("13")).ToBeVisible())
	require.NoError(t, button(main, "Confirm delete trip").Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(webappURL+"/trips"))
	require.NoError(t, expect.Locator(owner.Locator("#trip-list")).ToContainText("No trips yet"))
}
