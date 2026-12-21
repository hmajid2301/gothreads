package e2e

import (
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ETripStalePickExplainsConflict(t *testing.T) {
	t.Parallel()
	page, tripURL := createReviewTrip(t, "trip-stale-pick@example.com")
	createItemViaAPI(t, page, "Linen shirt", "Tops")
	createOutfitViaUI(t, page, "Dinner", "Linen shirt")
	gotoAndWait(t, page, tripURL)
	openTripPicker(t, page, "2027-06-15")
	reviewTripShrinkInOtherTab(t, page, tripURL, "2027-06-14")
	require.NoError(t, page.Locator("#picker-2027-06-15").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dinner"}).Click())
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText("Choose a date within this trip."))
	require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-15")).ToHaveCount(0))
	openTripPicker(t, page, "2027-06-14")
	require.NoError(t, page.Locator("#picker-2027-06-14").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dinner"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-14")).ToContainText("Dinner"))
}

func TestE2ETripStaleMoveExplainsMissingDates(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, source string
		removed      bool
	}{
		{name: "target removed", source: "2027-06-13"},
		{name: "source removed", source: "2027-06-14", removed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, tripURL := createReviewTrip(t, "trip-stale-move-"+tc.source+"@example.com")
			createItemViaAPI(t, page, "Linen shirt", "Tops")
			createOutfitViaUI(t, page, "Dinner", "Linen shirt")
			gotoAndWait(t, page, tripURL)
			openTripPicker(t, page, tc.source)
			require.NoError(t, page.Locator("#picker-"+tc.source).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Dinner"}).Click())
			from := page.Locator("#trip-day-" + tc.source)
			require.NoError(t, expect.Locator(from).ToContainText("Dinner"))
			require.NoError(t, from.GetByText("Day options").Click())
			to := from.GetByLabel("Move to")
			_, err := to.SelectOption(playwright.SelectOptionValues{Values: &[]string{"2027-06-15"}})
			require.NoError(t, err)
			reviewTripShrinkInOtherTab(t, page, tripURL, "2027-06-13")
			require.NoError(t, tripReviewButton(from, "Move look").Click())

			retry := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Rejected move"})
			require.NoError(t, expect.Locator(retry).ToContainText(tc.source))
			require.NoError(t, expect.Locator(retry).ToBeFocused(), "recovery must take focus after the rejected move")
			require.NoError(t, expect.Locator(retry).ToBeInViewport())
			require.NoError(t, expect.Locator(retry).ToContainText("2027-06-15"))
			move := tripReviewButton(retry, "Move look")
			if tc.removed {
				require.NoError(t, expect.Locator(retry).ToContainText("plan a new look"))
				require.NoError(t, expect.Locator(move).ToHaveCount(0))
				require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-13")).ToContainText("No look planned"))
				return
			}
			date := retry.GetByLabel("Move to")
			require.NoError(t, expect.Locator(date).ToHaveValue(""))
			_, err = date.SelectOption(playwright.SelectOptionValues{Values: &[]string{"2027-06-12"}})
			require.NoError(t, err)
			require.NoError(t, move.Click())
			require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-12")).ToContainText("Dinner"))
		})
	}
}

func TestE2ETripPackingDisablesControlsWhileSaving(t *testing.T) {
	t.Parallel()
	page, tripURL := createReviewTrip(t, "trip-packing-race@example.com")
	packing := page.Locator("#trip-packing")
	for _, name := range []string{"Linen shirt", "Cotton shirt"} {
		createItemViaAPI(t, page, name, "Tops")
		gotoAndWait(t, page, tripURL)
		require.NoError(t, packing.GetByText("+ Add extra").Click())
		require.NoError(t, packing.Locator("#trip-extra-form").GetByLabel(name).Check())
		require.NoError(t, tripReviewButton(packing, "Add 1").Click())
		require.NoError(t, expect.Locator(packing.GetByLabel("Packed "+name)).ToBeVisible())
	}
	createItemViaAPI(t, page, "Spare socks", "Accessories")
	gotoAndWait(t, page, tripURL)
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	require.NoError(t, packing.GetByText("+ Add extra").Click())
	require.NoError(t, page.Route(tripURL+"/packing", func(route playwright.Route) {
		close(started)
		<-release
		finished <- route.Continue()
	}, 1))
	first, second := packing.GetByLabel("Packed Linen shirt"), packing.GetByLabel("Packed Cotton shirt")
	packedCounter := packing.GetByLabel("Packed", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)})
	require.NoError(t, first.Check())
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first packing request did not reach the browser route")
	}
	// Click during the held request: the browser must not accept a local toggle it cannot save.
	require.NoError(t, second.Click(playwright.LocatorClickOptions{Force: playwright.Bool(true)}))
	require.NoError(t, expect.Locator(second).Not().ToBeChecked())
	require.NoError(t, expect.Locator(second).ToBeDisabled())
	require.NoError(t, expect.Locator(packing.GetByLabel("Search clothes")).ToBeDisabled())
	require.NoError(t, expect.Locator(tripReviewButton(packing, "Wear on departure").First()).ToBeDisabled())
	close(release)
	released = true
	require.NoError(t, <-finished)
	require.NoError(t, expect.Locator(packedCounter).ToContainText("1 / 2"))
	require.NoError(t, expect.Locator(second).ToBeEnabled())
	require.NoError(t, second.Check())
	require.NoError(t, expect.Locator(packedCounter).ToContainText("2 / 2"))
	gotoAndWait(t, page, tripURL)
	require.NoError(t, expect.Locator(first).ToBeChecked())
	require.NoError(t, expect.Locator(second).ToBeChecked())
}

func openTripPicker(t *testing.T, page playwright.Page, date string) {
	t.Helper()
	day := page.Locator("#trip-day-" + date)
	require.NoError(t, tripReviewButton(day, "Pick saved").Click())
	picker := page.Locator("#picker-" + date)
	require.NoError(t, picker.GetByLabel("Fits the weather").Uncheck())
	require.NoError(t, tripReviewButton(picker, "Apply filters").Click())
	require.NoError(t, expect.Locator(picker.GetByLabel("Fits the weather")).Not().ToBeChecked())
}

func tripReviewButton(scope playwright.Locator, name string) playwright.Locator {
	return scope.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
}

func createReviewTrip(t *testing.T, email string) (playwright.Page, string) {
	t.Helper()
	page := setupTestWithLogin(t, uniqueEmail(email))
	gotoAndWait(t, page, webappURL+"/trips")
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "New trip", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(webappURL+"/trips/new"))
	require.NoError(t, page.GetByLabel("Destination").Fill("Lisbon"))
	require.NoError(t, page.GetByLabel("Departure").Fill("2027-06-12"))
	require.NoError(t, page.GetByLabel("Return").Fill("2027-06-15"))
	require.NoError(t, tripReviewButton(page.Locator("main"), "Create trip").Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/trips/[0-9a-f-]+$`)))
	return page, page.URL()
}

func reviewTripShrinkInOtherTab(t *testing.T, page playwright.Page, tripURL, end string) {
	t.Helper()
	tab, err := page.Context().NewPage()
	require.NoError(t, err)
	defer func() { require.NoError(t, tab.Close()) }()
	gotoAndWait(t, tab, tripURL)
	main := tab.Locator("main")
	require.NoError(t, main.GetByText("Edit trip", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, main.GetByLabel("Return").Fill(end))
	require.NoError(t, tripReviewButton(main, "Save settings").Click())
	require.NoError(t, expect.Locator(tab.Locator("#trip-day-2027-06-15")).ToHaveCount(0))
}
