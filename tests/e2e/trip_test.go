package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ETripDraftPreview(t *testing.T) {
	page := setupTestWithLogin(t, "trip-draft@example.com")
	createItemViaAPI(t, page, "Trainers", "Shoes")
	createItemViaAPI(t, page, "Loafers", "Shoes")
	button := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	link := func(name string) playwright.Locator {
		return page.GetByRole("link", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	gotoAndWait(t, page, webappURL+"/trips")
	require.NoError(t, page.GetByLabel("Destination").Fill("Lisbon"))
	require.NoError(t, page.GetByLabel("Departure").Fill("2027-06-12"))
	require.NoError(t, page.GetByLabel("Return").Fill("2027-06-13"))
	require.NoError(t, page.GetByLabel("Shoe limit (pairs)").Fill("1"))
	require.NoError(t, button("Create trip").Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	tripURL := page.URL()
	first := page.Locator("#trip-day-2027-06-12")
	require.NoError(t, first.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Add look"}).Click())
	loafers, err := first.GetByLabel("Loafers").GetAttribute("value")
	require.NoError(t, err)
	require.NoError(t, first.GetByLabel("Trainers").Check())
	require.NoError(t, page.GetByLabel("Look name").Fill("Manual walk"))
	require.NoError(t, button("Save look").Click())
	require.NoError(t, expect.Locator(first).ToContainText("Manual walk"))
	registerSmockerMocks(t, fmt.Sprintf(`
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: trip outfit planner
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-trip","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"days\":[{\"date\":\"2027-06-12\",\"title\":\"Draft dinner\",\"item_ids\":[\"%s\"]},{\"date\":\"2027-06-13\",\"title\":\"Draft walk\",\"item_ids\":[\"%s\"]}]}"},"finish_reason":"stop"}]}
`, loafers, loafers))
	require.NoError(t, button("Generate AI draft").Click())
	preview := page.Locator("#trip-draft")
	require.NoError(t, expect.Locator(preview).ToContainText("Over shoe limit"))
	require.NoError(t, page.GetByLabel("Packed Trainers").Check())
	require.NoError(t, expect.Locator(preview).ToContainText("1 / 2 packed"))
	require.NoError(t, expect.Locator(first).ToContainText("Manual walk"))
	require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-13")).ToContainText("No look planned"))
	require.NoError(t, button("Apply to empty dates").Click())
	require.NoError(t, expect.Locator(first).ToContainText("Manual walk"))
	require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-13")).ToContainText("Draft walk"))
	require.NoError(t, button("Generate AI draft").Click())
	require.NoError(t, link("Preview replacing occupied dates").Click())
	require.NoError(t, expect.Locator(preview).ToContainText("1 / 1 shoe pairs"))
	require.NoError(t, expect.Locator(first).ToContainText("Manual walk"))
	_, err = button("Apply and replace occupied dates").Evaluate(`button => HTMLFormElement.prototype.submit.call(button.form)`, nil)
	require.NoError(t, err)
	require.NoError(t, expect.Page(page).ToHaveURL(tripURL))
	gotoAndWait(t, page, tripURL)
	require.NoError(t, expect.Locator(first).ToContainText("Draft dinner"))
}

func TestE2ETripManualPlanning(t *testing.T) {
	tag := uuid.Must(uuid.NewV7())
	owner := setupTestWithLogin(t, fmt.Sprintf("trip-owner-%s@example.com", tag))
	other := setupSecondUser(t, fmt.Sprintf("trip-other-%s@example.com", tag))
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
	require.NoError(t, button(owner.Locator("header"), "Account menu").Click())
	require.NoError(t, owner.Locator("header").GetByRole("menuitem", playwright.LocatorGetByRoleOptions{Name: "Trips", Exact: playwright.Bool(true)}).Click())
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

	picker := packing.Locator("#trip-extra-form")
	search := picker.GetByLabel("Search clothes")
	require.NoError(t, search.Fill("Train"))
	require.NoError(t, expect.Locator(picker.GetByLabel("Sandals")).ToBeHidden())
	require.NoError(t, picker.GetByLabel("Trainers").Check())
	require.NoError(t, button(packing, "Add 1").Click())
	require.NoError(t, expect.Locator(picker.GetByLabel("Trainers")).ToHaveCount(0))
	trainers := packing.GetByRole("listitem").Filter(playwright.LocatorFilterOptions{HasText: "Trainers"})
	require.NoError(t, button(trainers, "Remove extra").Click())
	require.NoError(t, picker.GetByLabel("Trainers").Check())

	// Exercise an ordinary HTML form submission after the enhanced forms.
	_, err := picker.Evaluate(`form => HTMLFormElement.prototype.submit.call(form)`, nil)
	require.NoError(t, err)
	require.NoError(t, expect.Page(owner).ToHaveURL(tripURL))
	require.NoError(t, expect.Locator(packing).ToContainText("2 / 2"))
	require.NoError(t, button(trainers, "Wear on departure").Click())
	require.NoError(t, expect.Locator(packing).ToContainText("1 worn + 1 to pack"))
	packed := packing.GetByLabel("Packed Loafers")
	require.NoError(t, packed.Check())
	require.NoError(t, expect.Locator(packing).ToContainText("1 / 2 packed"))
	require.NoError(t, search.Fill("Sandals"))
	require.NoError(t, picker.GetByLabel("Sandals").Check())
	require.NoError(t, button(packing, "Add 1").Click())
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
	require.NoError(t, owner.SetViewportSize(390, 812))
	require.NoError(t, owner.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open menu"}).Click())
	drawer := owner.Locator("#mobile-nav nav")
	require.NoError(t, expect.Locator(link(drawer, "Trips")).ToHaveAttribute("aria-current", "page"))
	require.NoError(t, button(drawer, "Close menu").Click())
	jump := link(main, "Go to packing checklist")
	require.NoError(t, jump.Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(tripURL+"#trip-packing"))
	require.NoError(t, expect.Locator(packing.GetByRole("heading")).ToBeInViewport())
	assertTripNoOverflow(t, owner)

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
	confirm := main.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Confirm date change"})
	require.NoError(t, expect.Locator(confirm).ToContainText("12 Jun 2027 – 13 Jun 2027"))
	require.NoError(t, expect.Locator(main.GetByLabel("Return")).ToHaveCount(0))
	require.NoError(t, expect.Locator(day("14")).ToContainText("Dinner"))
	require.NoError(t, button(confirm, "Edit settings").Click())
	require.NoError(t, expect.Locator(main.GetByLabel("Return")).ToHaveValue("2027-06-13"))
	require.NoError(t, expect.Locator(button(main, "Confirm dropping looks")).ToHaveCount(0))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-12"))
	require.NoError(t, button(main, "Save settings").Click())
	require.NoError(t, expect.Locator(confirm).ToContainText("12 Jun 2027 – 12 Jun 2027"))
	require.NoError(t, link(confirm, "Cancel date change").Click())
	require.NoError(t, expect.Locator(confirm).ToHaveCount(0))
	require.NoError(t, expect.Locator(day("14")).ToContainText("Dinner"))
	require.NoError(t, main.GetByText("Trip settings", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(main.GetByLabel("Return")).ToHaveValue("2027-06-15"))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-13"))
	require.NoError(t, button(main, "Save settings").Click())
	require.NoError(t, expect.Locator(confirm).ToContainText("12 Jun 2027 – 13 Jun 2027"))
	require.NoError(t, button(confirm, "Confirm dropping looks").Click())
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

func TestE2ETripStartedAlreadyPacked(t *testing.T) {
	page := setupTestWithLogin(t, fmt.Sprintf("trip-started-%s@example.com", uuid.Must(uuid.NewV7())))
	for name, category := range map[string]string{"Tee": "Tops", "Chinos": "Bottoms", "Boots": "Shoes"} {
		createItemViaAPI(t, page, name, category)
	}
	createOutfitViaUI(t, page, "Dinner", "Tee")

	today := time.Now().UTC()
	yesterday, tomorrow, last := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1), today.AddDate(0, 0, 2)
	gotoAndWait(t, page, webappURL+"/outfits")
	outfit, err := page.Locator("a[href^='/outfits/']:has-text('Dinner')").First().GetAttribute("href")
	require.NoError(t, err)
	resp, err := page.Request().Put(fmt.Sprintf("%s/calendar/days/%s", webappURL, yesterday.Format(time.DateOnly)), playwright.APIRequestContextPutOptions{
		Data: map[string]string{"outfit_id": strings.TrimPrefix(outfit, "/outfits/")},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	button := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	createTrip := func(destination string, departure time.Time) {
		gotoAndWait(t, page, webappURL+"/trips")
		require.NoError(t, page.GetByLabel("Destination").Fill(destination))
		require.NoError(t, page.GetByLabel("Departure").Fill(departure.Format(time.DateOnly)))
		require.NoError(t, page.GetByLabel("Return").Fill(last.Format(time.DateOnly)))
		require.NoError(t, button("Create trip").Click())
		require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	}
	day := func(date time.Time) playwright.Locator {
		return page.Locator(fmt.Sprintf("#trip-day-%s", date.Format(time.DateOnly)))
	}
	dayBox := func(date time.Time) playwright.Locator {
		return page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Copy to"}).GetByLabel(date.Format("Mon, 2 Jan"))
	}
	chooseDinner := func() {
		_, err := page.GetByLabel("Saved outfit").SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Dinner"}})
		require.NoError(t, err)
	}

	createTrip("Lisbon", yesterday)
	packing := page.Locator("#trip-packing")
	picker := packing.Locator("#trip-extra-form")
	require.NoError(t, picker.GetByLabel("Already in my bag").Check())
	require.NoError(t, picker.GetByLabel("Chinos").Check())
	require.NoError(t, picker.GetByLabel("Boots").Check())
	require.NoError(t, button("Add 2").Click())
	require.NoError(t, expect.Locator(packing).ToContainText("2 / 2 packed"))
	pickerBox, err := picker.BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, pickerBox)
	firstRow, err := packing.Locator("li").Filter(playwright.LocatorFilterOptions{Has: button("Remove extra")}).First().BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, firstRow)
	require.LessOrEqual(t, pickerBox.Y+pickerBox.Height, firstRow.Y)

	status := page.Locator(`#trip-workspace > p[role="status"]`)
	fill := button("Fill from calendar")
	require.NoError(t, fill.Click())
	require.NoError(t, expect.Locator(status).ToHaveText("Added 1 look."))
	require.NoError(t, expect.Locator(day(yesterday)).ToContainText("Dinner"))
	require.NoError(t, day(today).GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Add look"}).Click())
	chooseDinner()
	require.NoError(t, expect.Locator(dayBox(today)).ToBeChecked())
	require.NoError(t, dayBox(tomorrow).Check())
	require.NoError(t, button("Copy outfit").Click())
	require.NoError(t, expect.Locator(status).ToHaveText("Added 2 looks."))
	require.NoError(t, expect.Locator(day(today)).ToContainText("Dinner"))
	require.NoError(t, expect.Locator(day(tomorrow)).ToContainText("Dinner"))

	require.NoError(t, day(yesterday).GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Edit look"}).Click())
	chooseDinner()
	require.NoError(t, dayBox(yesterday).Uncheck())
	require.NoError(t, dayBox(tomorrow).Check())
	require.NoError(t, page.SetViewportSize(390, 812))
	assertTripNoOverflow(t, page)
	require.NoError(t, button("Copy outfit").Click())
	require.NoError(t, expect.Locator(status).ToHaveText("Added 0 looks. Skipped 1 day that already had one."))

	createTrip("Porto", tomorrow)
	require.NoError(t, expect.Locator(fill).ToHaveCount(0))
}

func assertTripNoOverflow(t *testing.T, page playwright.Page) {
	t.Helper()
	noOverflow, err := page.Evaluate(`() => document.documentElement.scrollWidth === document.documentElement.clientWidth && [...document.querySelectorAll('main section, main input, main select, main button')].every(el => el.getBoundingClientRect().right <= innerWidth)`)
	require.NoError(t, err)
	require.Equal(t, true, noOverflow)
}
