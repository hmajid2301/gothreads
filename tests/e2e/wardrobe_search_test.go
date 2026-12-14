package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobe_SearchAndFilter(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-search-%s@example.com", tag))
	createItemViaAPI(t, page, "Zephyr running tee", "Tops")
	createItemViaAPI(t, page, "Zephyr cargo trousers", "Bottoms")
	createItemViaAPI(t, page, "Plain hoodie", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	count := page.Locator("#wardrobe-count")
	require.NoError(t, expect.Locator(cards).ToHaveCount(3))

	require.NoError(t, page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search wardrobe"}).Fill("zeph"))
	require.NoError(t, page.WaitForURL("**/wardrobe?q=zeph*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(count).ToHaveText("2 items"))

	require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Bottoms')").Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?q=zeph&category=Bottoms*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(cards.First()).ToContainText("Zephyr cargo trousers"))
	require.NoError(t, expect.Locator(count).ToHaveText("1 item"))

	require.NoError(t, page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search wardrobe"}).Fill("hoodie"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-results")).ToContainText("No matches"))

	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?q=hoodie", webappURL))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Clear filters"}).First().Click())
	require.NoError(t, expect.Locator(cards).ToHaveCount(3))
}

func TestE2EWardrobe_UploadCompletionRefresh(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		status   int
		wantTops int
	}{
		{name: "successful refresh keeps browser history", status: http.StatusOK, wantTops: 2},
		{name: "failed refresh keeps the grid usable", status: http.StatusInternalServerError, wantTops: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-refresh-%s@example.com", uuid.Must(uuid.NewV7())))
			createItemViaAPI(t, page, "Original tee", "Tops")
			createItemViaAPI(t, page, "Original trousers", "Bottoms")

			wardrobeURL := fmt.Sprintf("%s/wardrobe", webappURL)
			gotoAndWait(t, page, wardrobeURL)
			cards := page.Locator("#wardrobe-grid a[href*='/items/']")
			require.NoError(t, expect.Locator(cards).ToHaveCount(2))
			require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Tops')").Click())
			require.NoError(t, page.WaitForURL("**/wardrobe?*category=Tops*"))
			require.NoError(t, expect.Locator(cards).ToHaveCount(1))
			filteredURL := page.URL()

			createItemViaAPI(t, page, "New tee", "Tops")
			if tt.status == http.StatusInternalServerError {
				require.NoError(t, page.Route(filteredURL, func(route playwright.Route) {
					_ = route.Fulfill(playwright.RouteFulfillOptions{
						Status: playwright.Int(tt.status), ContentType: playwright.String("text/plain"), Body: "Internal Server Error",
					})
				}, 1))
			}

			response, err := page.ExpectResponse(filteredURL, func() error {
				return page.Locator("body").DispatchEvent("item-upload-completed", nil)
			})
			require.NoError(t, err)
			require.Equal(t, tt.status, response.Status())
			require.NoError(t, expect.Locator(page.Locator("#wardrobe-filters.htmx-request, #wardrobe-filters .htmx-request")).ToHaveCount(0))
			require.NoError(t, expect.Locator(cards).ToHaveCount(tt.wantTops))
			require.Equal(t, filteredURL, page.URL())

			if tt.status == http.StatusOK {
				_, err := page.GoBack()
				require.NoError(t, err)
				require.NoError(t, expect.Page(page).ToHaveURL(wardrobeURL))
			} else {
				require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Bottoms')").Click())
				require.NoError(t, page.WaitForURL("**/wardrobe?*category=Bottoms*"))
				require.NoError(t, expect.Locator(cards).ToHaveCount(1))
				require.NoError(t, expect.Locator(cards.First()).ToContainText("Original trousers"))
			}
		})
	}
}

func TestE2EWardrobe_UploadCompletionFilterOverlap(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		refreshFirst bool
		firstUpload  string
		switchFilter bool
		wantCategory string
		wantCards    []string
	}{
		{
			name:         "completion during a filter refreshes the stale result",
			firstUpload:  "Tops",
			wantCategory: "Tops",
			wantCards:    []string{"New item", "Original tee"},
		},
		{
			name:         "filter wins over an in-flight refresh",
			refreshFirst: true,
			switchFilter: true,
			wantCategory: "Bottoms",
			wantCards:    []string{"Original trousers"},
		},
		{
			name:         "second completion cannot discard a newer filter",
			firstUpload:  "Tops",
			switchFilter: true,
			wantCategory: "Bottoms",
			wantCards:    []string{"New trousers", "Original trousers"},
		},
		{
			name:         "completion during a refresh keeps category order",
			refreshFirst: true,
			firstUpload:  "Shoes",
			wantCards:    []string{"Original tee", "Original trousers", "New item"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-overlap-%s@example.com", uuid.Must(uuid.NewV7())))
			createItemViaAPI(t, page, "Original tee", "Tops")
			createItemViaAPI(t, page, "Original trousers", "Bottoms")
			wardrobeURL := fmt.Sprintf("%s/wardrobe", webappURL)
			gotoAndWait(t, page, wardrobeURL)
			cards := page.Locator("#wardrobe-grid a[href*='/items/']")
			require.NoError(t, expect.Locator(cards).ToHaveCount(2))
			complete := func() {
				require.NoError(t, page.Locator("body").DispatchEvent("item-upload-completed", nil))
			}

			first := holdNextWardrobeRequest(t, page)
			if tt.refreshFirst {
				complete()
			} else {
				require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Tops')").Click())
			}
			releaseFirst := holdWardrobeResponse(t, first)
			if tt.firstUpload != "" {
				createItemViaAPI(t, page, "New item", tt.firstUpload)
				complete()
			}
			if tt.switchFilter {
				second := holdNextWardrobeRequest(t, page)
				require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Bottoms')").Click())
				releaseSecond := holdWardrobeResponse(t, second)
				if !tt.refreshFirst {
					createItemViaAPI(t, page, "New trousers", "Bottoms")
					complete()
				}
				releaseSecond()
				require.NoError(t, page.WaitForURL("**/wardrobe?*category=Bottoms*", playwright.PageWaitForURLOptions{Timeout: playwright.Float(5000)}))
			}
			releaseFirst()

			require.NoError(t, expect.Locator(page.Locator("#wardrobe-filters.htmx-request, #wardrobe-filters .htmx-request")).ToHaveCount(0))
			require.NoError(t, expect.Locator(cards).ToContainText(tt.wantCards))
			require.NoError(t, expect.Locator(cards).ToHaveCount(len(tt.wantCards)))
			if tt.wantCategory == "" {
				require.Equal(t, wardrobeURL, page.URL())
			} else {
				require.Contains(t, page.URL(), fmt.Sprintf("category=%s", tt.wantCategory))
			}
		})
	}
}

func TestE2EWardrobe_MobileFilterSheet(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-sheet-%s@example.com", tag))
	require.NoError(t, page.SetViewportSize(390, 844))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Sheet Tee", Category: "Tops", Brand: "Uniqlo"})
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Sheet Jeans", Category: "Bottoms", Brand: "H&M"})

	require.NoError(t, page.AddInitScript(playwright.Script{Content: playwright.String("localStorage.removeItem('wardrobeInsightsOpen')")}))
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	waitForAlpine(t, page)

	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	brand := page.Locator("select[name='brand']")
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-insights")).ToBeHidden())
	require.NoError(t, expect.Locator(brand).ToBeHidden())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open filters"}).Click())
	require.NoError(t, expect.Locator(brand).ToBeVisible())
	_, err := brand.SelectOption(playwright.SelectOptionValues{Values: &[]string{"H&M"}})
	require.NoError(t, err)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Done"}).Click())

	require.NoError(t, page.WaitForURL("**/wardrobe?*brand=H%26M*"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator("#filters-count")).ToHaveText("Filters (1)"))
	chip := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Brand: H&M"})
	require.NoError(t, expect.Locator(chip).ToBeVisible())

	require.NoError(t, chip.Click())
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("#active-filters a[aria-label^='Remove filter:']")).ToHaveCount(0))

	fits, err := page.Evaluate("() => document.documentElement.scrollWidth <= window.innerWidth")
	require.NoError(t, err)
	require.Equal(t, true, fits)
}

func holdNextWardrobeRequest(t *testing.T, page playwright.Page) <-chan playwright.Route {
	t.Helper()

	started := make(chan playwright.Route, 1)
	require.NoError(t, page.Route("**/wardrobe?*", func(route playwright.Route) {
		started <- route
		<-t.Context().Done()
	}, 1))
	return started
}

func holdWardrobeResponse(t *testing.T, started <-chan playwright.Route) func() {
	t.Helper()

	var route playwright.Route
	select {
	case route = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("wardrobe request did not reach the browser route")
	}
	response, err := route.Fetch()
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.Status())
	return func() {
		t.Helper()
		require.NoError(t, route.Fulfill(playwright.RouteFulfillOptions{Response: response}))
	}
}
