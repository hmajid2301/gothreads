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

func TestE2ETripFillTheRest(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("trip-draft@example.com"))
	createItemViaAPI(t, page, "Trainers", "Shoes")
	createItemViaAPI(t, page, "Loafers", "Shoes")
	createOutfitViaUI(t, page, "Manual walk", "Trainers")
	loafers := tripItemID(t, page, "Loafers")
	button := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	gotoAndWait(t, page, webappURL+"/trips")
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "+ New trip", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(webappURL+"/trips/new"))
	require.NoError(t, page.GetByLabel("Destination").Fill("Lisbon"))
	require.NoError(t, page.GetByLabel("Departure").Fill("2027-06-12"))
	require.NoError(t, page.GetByLabel("Return").Fill("2027-06-13"))
	require.NoError(t, button("Create trip").Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	first := page.Locator("#trip-day-2027-06-12")
	require.NoError(t, first.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Pick saved", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, first.Locator("#picker-2027-06-12").GetByLabel("Fits the weather").Uncheck())
	applyTripPickerFilters(t, first.Locator("#picker-2027-06-12"))
	require.NoError(t, first.Locator("#picker-2027-06-12").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Manual walk"}).Click())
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
	require.NoError(t, button("✨ Fill 1 day").Click())
	second := page.Locator("#trip-day-2027-06-13")
	require.NoError(t, expect.Locator(second).ToContainText("Draft walk"))
	require.NoError(t, expect.Locator(second).ToContainText("✨ proposed"))
	require.NoError(t, expect.Locator(first).ToContainText("Manual walk"))
	require.NoError(t, expect.Locator(first).Not().ToContainText("✨ proposed"))

	require.NoError(t, button("✓ Confirm 1").Click())
	sheet := page.Locator("#trip-confirm")
	require.NoError(t, expect.Locator(sheet).ToContainText("New combination"))
	require.NoError(t, sheet.GetByLabel("Outfit name").Fill("Loafer stroll"))
	require.NoError(t, button("✓ Confirm selected").Click())
	require.NoError(t, expect.Locator(second).ToContainText("Loafer stroll"))
	require.NoError(t, expect.Locator(second).Not().ToContainText("✨ proposed"))
	gotoAndWait(t, page, webappURL+"/calendar?date=2027-06-13")
	require.NoError(t, expect.Locator(page.Locator("#day-2027-06-13")).ToContainText("Loafer stroll"))
}

func TestE2ETripManualPlanning(t *testing.T) {
	t.Parallel()
	tag := uuid.Must(uuid.NewV7())
	owner := setupTestWithLogin(t, fmt.Sprintf("trip-owner-%s@example.com", tag))
	other := setupSecondUser(t, fmt.Sprintf("trip-other-%s@example.com", tag))
	for name, category := range map[string]string{"Linen shirt": "Tops", "Trainers": "Shoes", "Loafers": "Shoes", "Sandals": "Shoes"} {
		createItemViaAPI(t, owner, name, category)
	}
	createItemViaAPI(t, other, "Private blue shirt", "Tops")
	createOutfitViaUI(t, owner, "Dinner", "Linen shirt")
	createOutfitViaUI(t, owner, "Loafer day", "Loafers")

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
	require.NoError(t, button(owner.Locator("header"), "More").Click())
	require.NoError(t, owner.Locator("header").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Trips", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(webappURL+"/trips"))
	require.NoError(t, owner.GetByRole("link", playwright.PageGetByRoleOptions{Name: "+ New trip", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(webappURL+"/trips/new"))
	require.NoError(t, main.GetByLabel("Destination").Fill("Lisbon"))
	require.NoError(t, main.GetByLabel("Departure").Fill("2027-06-12"))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-15"))
	require.NoError(t, button(main, "Create trip").Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	tripURL := owner.URL()
	day := func(date string) playwright.Locator { return owner.Locator("#trip-day-2027-06-" + date) }
	packing := owner.Locator("#trip-packing")
	shoesCounter := packing.GetByLabel("Shoes", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)})
	packedCounter := packing.GetByLabel("Packed", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)})
	pick := func(date, outfit string) {
		require.NoError(t, button(day(date), "Pick saved").Click())
		picker := day(date).Locator("#picker-2027-06-" + date)
		require.NoError(t, picker.GetByLabel("Fits the weather").Uncheck())
		applyTripPickerFilters(t, picker)
		require.NoError(t, picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: outfit}).Click())
	}
	pick("13", "Loafer day")
	require.NoError(t, expect.Locator(day("13").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Loafer day →", Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, day("13").GetByText("Day options").Click())
	selectLabel(day("13").GetByLabel("Move to"), "Mon, 14 Jun")
	require.NoError(t, day("13").GetByLabel("Move to").Press("Tab"))
	require.NoError(t, button(day("13"), "Move look").Press("Enter"))
	require.NoError(t, expect.Locator(day("14")).ToContainText("Loafer day"))
	require.NoError(t, expect.Locator(day("13")).ToContainText("No look planned"))
	pick("12", "Dinner")
	require.NoError(t, expect.Locator(day("12").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Dinner →", Exact: playwright.Bool(true)})).ToBeVisible())

	require.NoError(t, packing.GetByText("+ Add extra").Click())
	picker := packing.Locator("#trip-extra-form")
	search := picker.GetByLabel("Search clothes")
	require.NoError(t, search.Fill("Train"))
	require.NoError(t, expect.Locator(picker.GetByLabel("Sandals")).ToBeHidden())
	require.NoError(t, picker.GetByLabel("Trainers").Check())
	require.NoError(t, button(packing, "Add 1").Click())
	require.NoError(t, expect.Locator(picker.GetByLabel("Trainers")).ToHaveCount(0))
	trainers := packing.GetByRole("listitem").Filter(playwright.LocatorFilterOptions{HasText: "Trainers"})
	require.NoError(t, button(trainers, "Remove extra").Click())
	require.NoError(t, expect.Locator(trainers).ToHaveCount(0))
	require.NoError(t, packing.GetByText("+ Add extra").Click())
	require.NoError(t, picker.GetByLabel("Trainers").Check())

	// Exercise an ordinary HTML form submission after the enhanced forms.
	_, err := picker.Evaluate(`form => HTMLFormElement.prototype.submit.call(form)`, nil)
	require.NoError(t, err)
	require.NoError(t, expect.Page(owner).ToHaveURL(tripURL))
	require.NoError(t, expect.Locator(shoesCounter).ToHaveText(regexp.MustCompile(`^\s*2\s*shoes · limit 2\s*$`)))
	require.NoError(t, button(trainers, "Wear on departure").Click())
	packed := packing.GetByLabel("Packed Linen shirt")
	require.NoError(t, packed.Check())
	require.NoError(t, expect.Locator(packedCounter).ToContainText("1 / 2"))
	require.NoError(t, packing.GetByText("+ Add extra").Click())
	require.NoError(t, search.Fill("Sandals"))
	require.NoError(t, picker.GetByLabel("Sandals").Check())
	require.NoError(t, button(packing, "Add 1").Click())
	require.NoError(t, expect.Locator(shoesCounter).ToHaveText(regexp.MustCompile(`^\s*3\s*shoes · limit 2\s*$`)))
	require.NoError(t, expect.Locator(packing).ToContainText("Over shoe limit"))

	gotoAndWait(t, owner, tripURL)
	require.NoError(t, expect.Locator(day("12")).ToBeVisible())
	require.NoError(t, expect.Locator(day("15")).ToBeVisible())
	require.NoError(t, expect.Locator(day("14")).ToContainText("Loafer day"))
	require.NoError(t, expect.Locator(packed).ToBeChecked())
	require.NoError(t, expect.Locator(shoesCounter).ToHaveText(regexp.MustCompile(`^\s*3\s*shoes · limit 2\s*$`)))
	besideDays, err := owner.Evaluate(`() => document.querySelector('#trip-packing').getBoundingClientRect().left > document.querySelector('#trip-day-2027-06-12').getBoundingClientRect().right`)
	require.NoError(t, err)
	require.Equal(t, true, besideDays)
	require.NoError(t, owner.SetViewportSize(390, 812))
	require.NoError(t, owner.GetByRole("button", playwright.PageGetByRoleOptions{Name: "More", Exact: playwright.Bool(true)}).Click())
	sheet := owner.Locator("#more-sheet")
	require.NoError(t, expect.Locator(link(sheet, "Trips")).ToHaveAttribute("aria-current", "page"))
	require.NoError(t, button(sheet, "Close").Click())
	jump := link(main, "Packing checklist →")
	require.NoError(t, jump.Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(tripURL+"?mode=packing"))
	require.NoError(t, expect.Locator(packing.GetByRole("heading")).ToBeInViewport())
	assertTripNoOverflow(t, owner)

	resp, err := other.Goto(tripURL)
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	status, err := other.Evaluate(fmt.Sprintf(`async () => (await fetch(%q, {method: 'POST', body: new URLSearchParams({confirm_delete: 'yes'})})).status`, tripURL+"/delete"))
	require.NoError(t, err)
	require.InDelta(t, 404, status, 0)

	require.NoError(t, owner.SetViewportSize(1280, 800))
	shareURL := createOutfitShareLink(t, owner, "Dinner")
	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	require.NoError(t, expect.Locator(viewer.Locator(`a[href='/trips']`)).ToHaveCount(0))
	resp, err = viewer.Goto(shareURL + "/trips")
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	gotoAndWait(t, viewer, tripURL)
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/login(?:\?|$)`)))

	gotoAndWait(t, owner, tripURL)
	require.NoError(t, main.GetByText("Edit trip", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Press("Enter"))
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-11"))
	require.NoError(t, button(main, "Save settings").Click())
	require.NoError(t, expect.Locator(main).ToContainText("between 1 and 14 days"))
	require.NoError(t, expect.Locator(main.GetByLabel("Return")).ToHaveValue("2027-06-11"))
	// Confirmed days are calendar days: shortening the trip drops them from the trip, never from the calendar.
	require.NoError(t, main.GetByLabel("Return").Fill("2027-06-13"))
	require.NoError(t, button(main, "Save settings").Click())
	require.NoError(t, expect.Locator(day("14")).ToHaveCount(0))
	require.NoError(t, expect.Locator(packing).Not().ToContainText("Over shoe limit"))
	gotoAndWait(t, owner, webappURL+"/calendar?date=2027-06-14")
	require.NoError(t, expect.Locator(owner.Locator("#day-2027-06-14")).ToContainText("Loafer day"))
	gotoAndWait(t, owner, tripURL)
	require.NoError(t, main.GetByText("Edit trip", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, button(main, "Delete trip…").Click())
	require.NoError(t, expect.Locator(button(main, "Confirm delete trip")).ToBeVisible())
	require.NoError(t, expect.Locator(day("13")).ToBeVisible())
	require.NoError(t, button(main, "Confirm delete trip").Click())
	require.NoError(t, expect.Page(owner).ToHaveURL(webappURL+"/trips"))
	require.NoError(t, expect.Locator(owner.Locator("#trip-list")).ToContainText("No trips yet"))
}

func TestE2ETripStartedAlreadyPacked(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("trip-started-%s@example.com", uuid.Must(uuid.NewV7())))
	for name, category := range map[string]string{"Tee": "Tops", "Chinos": "Bottoms", "Boots": "Shoes", "Cap": "Accessories"} {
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
	createTrip := func(destination string, departure, ret time.Time) {
		gotoAndWait(t, page, webappURL+"/trips")
		require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "+ New trip", Exact: playwright.Bool(true)}).Click())
		require.NoError(t, expect.Page(page).ToHaveURL(webappURL+"/trips/new"))
		require.NoError(t, page.GetByLabel("Destination").Fill(destination))
		require.NoError(t, page.GetByLabel("Departure").Fill(departure.Format(time.DateOnly)))
		require.NoError(t, page.GetByLabel("Return").Fill(ret.Format(time.DateOnly)))
		require.NoError(t, button("Create trip").Click())
		require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	}
	day := func(date time.Time) playwright.Locator {
		return page.Locator(fmt.Sprintf("#trip-day-%s", date.Format(time.DateOnly)))
	}

	createTrip("Lisbon", yesterday, last)
	packing := page.Locator("#trip-packing")
	require.NoError(t, expect.Locator(day(yesterday)).ToContainText("Dinner"))
	require.NoError(t, expect.Locator(packing.GetByLabel("Packed Tee")).ToBeVisible())
	require.NoError(t, expect.Locator(packing).ToContainText("1 planned item isn’t packed yet"))
	packedCounter := packing.GetByLabel("Packed", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)})
	require.NoError(t, packing.GetByText("+ Add extra").Click())
	picker := packing.Locator("#trip-extra-form")
	require.NoError(t, expect.Locator(picker.GetByLabel("Tee")).ToHaveCount(0))
	require.NoError(t, picker.GetByLabel("Already in my bag").Check())
	require.NoError(t, picker.GetByLabel("Chinos").Check())
	require.NoError(t, picker.GetByLabel("Boots").Check())
	require.NoError(t, button("Add 2").Click())
	require.NoError(t, expect.Locator(packedCounter).ToContainText("2 / 3"))
	require.NoError(t, packing.GetByText("+ Add extra").Click())
	require.NoError(t, expect.Locator(picker.GetByLabel("Chinos")).ToHaveCount(0))
	require.NoError(t, expect.Locator(picker.GetByLabel("Boots")).ToHaveCount(0))
	pickerBox, err := picker.BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, pickerBox)
	firstRow, err := packing.Locator("li").Filter(playwright.LocatorFilterOptions{Has: button("Remove extra")}).First().BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, firstRow)
	require.LessOrEqual(t, pickerBox.Y+pickerBox.Height, firstRow.Y)

	status := page.Locator(`#trip-workspace > p[role="status"]`)
	tripURL := page.URL()
	gotoAndWait(t, page, tripURL)
	require.NoError(t, expect.Locator(button("✨ Fill 3 days")).ToBeEnabled())
	require.NoError(t, expect.Locator(day(yesterday)).ToContainText("Dinner"))
	require.NoError(t, day(today).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Pick saved", Exact: playwright.Bool(true)}).Click())
	dayPicker := day(today).Locator(fmt.Sprintf("#picker-%s", today.Format(time.DateOnly)))
	require.NoError(t, dayPicker.GetByLabel("Fits the weather").Uncheck())
	applyTripPickerFilters(t, dayPicker)
	require.NoError(t, dayPicker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dinner"}).Click())
	require.NoError(t, expect.Locator(day(today).GetByText("Day options")).ToBeVisible())
	require.NoError(t, expect.Locator(day(today)).ToContainText("Dinner"))

	// Picking for today saves through the calendar, so it is logged as worn.
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?date=%s", webappURL, today.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#day-%s", today.Format(time.DateOnly)))).Not().ToContainText("Planned"))
	gotoAndWait(t, page, tripURL)

	require.NoError(t, day(today).GetByText("Day options").Click())
	_, err = day(today).GetByLabel("Copy to another day…").SelectOption(playwright.SelectOptionValues{Values: &[]string{tomorrow.Format(time.DateOnly)}})
	require.NoError(t, err)
	require.NoError(t, day(today).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Copy", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(status).ToHaveText("Added 1 look."))
	require.NoError(t, expect.Locator(day(tomorrow)).ToContainText("Dinner"))
	require.NoError(t, expect.Locator(button("✨ Fill 1 day")).ToBeVisible())
	require.NoError(t, page.SetViewportSize(390, 812))
	assertTripNoOverflow(t, page)
	require.NoError(t, page.SetViewportSize(1280, 800))

	createTrip("Porto", last.AddDate(0, 0, 1), last.AddDate(0, 0, 1))
	require.NoError(t, expect.Locator(button("✨ Fill 1 day")).ToBeVisible())
}

func tripItemID(t *testing.T, page playwright.Page, name string) string {
	t.Helper()
	gotoAndWait(t, page, webappURL+"/wardrobe")
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a:has-text('%s')", name)).First().GetAttribute("href")
	require.NoError(t, err)
	return strings.TrimPrefix(href, "/items/")
}

func assertTripNoOverflow(t *testing.T, page playwright.Page) {
	t.Helper()
	noOverflow, err := page.Evaluate(`() => document.documentElement.scrollWidth === document.documentElement.clientWidth && [...document.querySelectorAll('main section, main input, main select, main button')].every(el => el.getBoundingClientRect().right <= innerWidth)`)
	require.NoError(t, err)
	require.Equal(t, true, noOverflow)
}

func applyTripPickerFilters(t *testing.T, picker playwright.Locator) {
	t.Helper()
	page, err := picker.Page()
	require.NoError(t, err)
	apply := picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Apply filters", Exact: playwright.Bool(true)})
	_, err = page.ExpectResponse(regexp.MustCompile(`/pick\?filters=1`), func() error { return apply.Click() })
	require.NoError(t, err)
	require.NoError(t, expect.Locator(picker.Locator(".htmx-request")).ToHaveCount(0))
}
