package e2e

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ELaundry(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("laundry@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL)

	button := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	link := func(name string) playwright.Locator {
		return page.GetByRole("link", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	grid := page.Locator("#wardrobe-grid")

	require.NoError(t, button("More").Click())
	require.NoError(t, expect.Locator(link("Wishlist")).ToBeVisible())
	require.NoError(t, link("Laundry").Click())
	require.NoError(t, expect.Locator(grid).ToContainText("Chambray Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#more-links")).ToBeHidden())
	require.NoError(t, expect.Locator(button("Mark all shown as washed")).ToBeVisible())

	filters := page.Locator("#wardrobe-filters")
	require.NoError(t, filters.Locator(`details[data-facet="fit"] summary`).Click())
	require.NoError(t, filters.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="fit"][value="unset"]`)}).Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?*fit=unset*"))
	require.NoError(t, expect.Locator(filters.Locator(`input[name="fit"][value="unset"]`)).ToBeChecked())
	pendingFilter := holdNextWardrobeRequest(t, page)
	require.NoError(t, filters.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="swatch"][value="Navy"]`)}).Click())
	releaseFilter := holdWardrobeResponse(t, pendingFilter)
	require.NoError(t, expect.Locator(page.Locator("[inert] > #wardrobe-results")).ToHaveCount(1))
	releaseFilter()
	jeans := button("Mark washed: Dark Straight Jeans")
	suit := button("Mark washed: Navy Check Suit")
	require.NoError(t, expect.Locator(jeans).ToBeVisible())
	require.NoError(t, expect.Locator(suit).ToBeVisible())
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Chambray Shirt"))
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Brown Work Boots"))
	washAll := button("Mark all shown as washed")
	confirmation := make(chan string, 1)
	page.Once("dialog", func(d playwright.Dialog) {
		confirmation <- d.Message()
		_ = d.Dismiss()
	})
	require.NoError(t, washAll.Click())
	select {
	case message := <-confirmation:
		require.Equal(t, "Mark 2 items as washed?", message)
	default:
		t.Fatal("expected a bulk wash confirmation")
	}
	gotoAndWait(t, page, page.URL())
	require.NoError(t, expect.Locator(jeans).ToBeVisible())
	require.NoError(t, expect.Locator(suit).ToBeVisible())

	page.Once("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	require.NoError(t, washAll.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Marked washed: 2 items"))
	require.NoError(t, expect.Locator(washAll).ToBeHidden())
	require.Contains(t, page.URL(), "fit=unset")

	require.NoError(t, page.SetViewportSize(390, 844))
	require.NoError(t, button("Open menu").Click())
	require.NoError(t, expect.Locator(page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "More"}).GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Laundry"})).ToHaveAttribute("aria-current", "page"))
	require.NoError(t, link("Laundry").Click())
	require.NoError(t, expect.Locator(grid).ToContainText("Chambray Shirt"))
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Dark Straight Jeans"))
	pendingWash := make(chan playwright.Route, 1)
	require.NoError(t, page.Route("**/items/bulk", func(route playwright.Route) {
		pendingWash <- route
		<-t.Context().Done()
	}, 1))
	require.NoError(t, button("Mark washed: Chambray Shirt").Click())
	require.NoError(t, page.GetByRole("searchbox").Fill("Chambray"))
	require.NoError(t, expect.Locator(grid.Locator("a")).ToHaveCount(1))
	require.NoError(t, expect.Locator(grid).ToContainText("Chambray Shirt"))
	holdWardrobeResponse(t, pendingWash)()
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Chambray Shirt"))

	gotoAndWait(t, page, webappURL+"/wardrobe?q=Grey+Everyday+Tee")
	require.NoError(t, grid.GetByText("Grey Everyday Tee", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#laundry-status")).ToContainText("Clean · 1 wear left"))
	require.NoError(t, button("Already washed it").Click())
	require.NoError(t, expect.Locator(page.Locator("#laundry-status")).ToContainText("Clean · 5 wears left"))
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("4 times"))
}

func TestE2ELaundryBulkBarStaysHiddenAfterSingleWash(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("laundry-bulk-bar@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, webappURL+"/wardrobe?due=1")
	grid := page.Locator("#wardrobe-grid")
	bulkBar := page.Locator("#bulk-items")
	require.NoError(t, expect.Locator(grid).ToContainText("Chambray Shirt"))
	require.NoError(t, expect.Locator(bulkBar).ToBeHidden())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Mark washed: Chambray Shirt"}).Click())

	require.NoError(t, expect.Locator(grid).Not().ToContainText("Chambray Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-results.htmx-settling, #wardrobe-results .htmx-settling")).ToHaveCount(0))
	require.NoError(t, expect.Locator(grid.Locator("a").First()).ToBeVisible())
	require.NoError(t, expect.Locator(bulkBar).ToBeAttached())
	require.NoError(t, expect.Locator(bulkBar).ToBeHidden())
}
