package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobeRail_Filters(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/wardrobe")

	rail := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Filters"})
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	require.NoError(t, expect.Locator(rail).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open filters"})).ToBeHidden())
	require.NoError(t, expect.Locator(cards).ToHaveCount(16))

	favourites := rail.GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: "Favourites"})
	require.NoError(t, rail.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="fav"]`)}).Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?fav=1"))
	require.NoError(t, expect.Locator(favourites).ToBeChecked())
	require.NoError(t, expect.Locator(cards).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-heading")).ToContainText("· 1"))

	require.NoError(t, rail.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="fav"]`)}).Click())
	require.NoError(t, page.WaitForURL(func(url string) bool { return !strings.Contains(url, "fav=") }))
	require.NoError(t, expect.Locator(cards).ToHaveCount(16))

	require.NoError(t, rail.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="swatch"][value="Navy"]`)}).Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?swatch=Navy"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(3))
	chip := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Colour: Navy"})
	require.NoError(t, expect.Locator(chip).ToBeVisible())

	require.NoError(t, chip.Click())
	require.NoError(t, expect.Locator(cards).ToHaveCount(16))
	require.NoError(t, expect.Locator(chip).ToHaveCount(0))
	require.NoError(t, expect.Locator(rail.Locator(`input[name="swatch"][value=""]`)).ToBeChecked())
}

func TestE2EWardrobeRail_BulkBarClearsRail(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail-bulk@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/wardrobe")

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Select", Exact: playwright.Bool(true)}).Click())
	bulk := page.Locator("#bulk-items")
	require.NoError(t, expect.Locator(bulk).ToBeVisible())
	rail := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Filters"})
	require.NoError(t, expect.Locator(rail).ToHaveClass(regexp.MustCompile(`lg:pb-48`)))

	_, err := page.Evaluate("() => window.scrollTo(0, document.body.scrollHeight)")
	require.NoError(t, err)
	_, err = rail.Evaluate("el => el.scrollTop = el.scrollHeight", nil)
	require.NoError(t, err)
	last := rail.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Archived (7) →"})
	require.NoError(t, expect.Locator(last).ToBeInViewport())

	lastBox, err := last.BoundingBox()
	require.NoError(t, err)
	bulkBox, err := bulk.BoundingBox()
	require.NoError(t, err)
	require.LessOrEqual(t, lastBox.Y+lastBox.Height, bulkBox.Y, "the bulk bar covers the end of the rail")
}

func TestE2EWardrobeRail_ArchivedCategories(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail-archived@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/wardrobe?archived=1")

	rail := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Filters"})
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	require.NoError(t, expect.Locator(cards).ToHaveCount(7))
	require.NoError(t, expect.Locator(rail.Locator(`input[name="category"][value="Dresses"]`)).ToHaveCount(1))
	outerwear := rail.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="category"][value="Outerwear"]`)})
	require.NoError(t, expect.Locator(outerwear).ToHaveText("Outerwear"))

	require.NoError(t, outerwear.Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?archived=1&category=Outerwear"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-heading")).ToContainText("Archived"))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-heading")).ToContainText("· 2"))
}

func TestE2EWardrobeRail_HistoryRestoresFilters(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail-history@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/wardrobe")

	rail := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Filters"})
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	category := func(name string) playwright.Locator {
		return rail.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(fmt.Sprintf(`input[name="category"][value=%q]`, name))})
	}
	require.NoError(t, category("Tops").Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?category=Tops"))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-heading")).ToContainText("Tops"))
	tops, err := cards.Count()
	require.NoError(t, err)

	require.NoError(t, category("Shoes").Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?category=Shoes"))
	require.NoError(t, expect.Locator(cards).ToHaveCount(4))

	_, err = page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL("**/wardrobe?category=Tops"))
	require.NoError(t, expect.Locator(rail.Locator(`input[name="category"][value="Tops"]`)).ToBeChecked())
	require.NoError(t, expect.Locator(rail.Locator(`input[name="category"][value="Shoes"]`)).Not().ToBeChecked())
	require.NoError(t, expect.Locator(cards).ToHaveCount(tops))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-heading")).ToContainText("Tops"))

	_, err = page.GoForward()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL("**/wardrobe?category=Shoes"))
	require.NoError(t, expect.Locator(rail.Locator(`input[name="category"][value="Shoes"]`)).ToBeChecked())
	require.NoError(t, expect.Locator(cards).ToHaveCount(4))
}

func TestE2EWardrobeRail_BulkActionRefreshesCounts(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail-refresh@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/wardrobe")

	rail := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Filters"})
	favourites := rail.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="fav"]`)})
	require.NoError(t, expect.Locator(favourites).ToHaveText(regexp.MustCompile(`Favourites\s*1$`)))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Select", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Select all shown"}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "★ Favourite"}).Click())

	require.NoError(t, expect.Locator(favourites).ToHaveText(regexp.MustCompile(`Favourites\s*16$`)))
}

func TestE2EWardrobeRail_MobileSheetShowsCount(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail-sheet@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, webappURL+"/wardrobe")

	sheet := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Filters"})
	require.NoError(t, expect.Locator(sheet).ToBeHidden())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open filters"}).Click())
	require.NoError(t, expect.Locator(sheet).ToBeVisible())
	require.NoError(t, expect.Locator(sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show 16 pieces"})).ToBeVisible())

	require.NoError(t, sheet.Locator("label", playwright.LocatorLocatorOptions{Has: page.Locator(`input[name="category"][value="Shoes"]`)}).Click())
	require.NoError(t, page.WaitForURL("**/wardrobe?category=Shoes"))
	show := sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show 4 pieces"})
	require.NoError(t, expect.Locator(show).ToBeVisible())

	require.NoError(t, show.Click())
	require.NoError(t, expect.Locator(sheet).ToBeHidden())
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid a[href*='/items/']")).ToHaveCount(4))
	require.NoError(t, expect.Locator(page.Locator("#filters-count")).ToHaveText("Filters · 1"))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-heading")).ToContainText("· 4 of 4"))
}

func TestE2EWardrobeRail_MobileSheetFocus(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("wardrobe-rail-focus@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, webappURL+"/wardrobe")

	open := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open filters"})
	sheet := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Filters"})
	closeButton := sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close filters"})
	show := sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show 16 pieces"})
	require.NoError(t, open.Click())
	require.NoError(t, expect.Locator(sheet).ToBeFocused())

	require.NoError(t, page.Keyboard().Press("Shift+Tab"))
	require.NoError(t, expect.Locator(show).ToBeFocused())
	require.NoError(t, page.Keyboard().Press("Tab"))
	require.NoError(t, expect.Locator(closeButton).ToBeFocused())
	require.NoError(t, page.Keyboard().Press("Shift+Tab"))
	require.NoError(t, expect.Locator(show).ToBeFocused())

	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(sheet).ToBeHidden())
	require.NoError(t, expect.Locator(open).ToBeFocused())

	require.NoError(t, open.Click())
	require.NoError(t, closeButton.Click())
	require.NoError(t, expect.Locator(sheet).ToBeHidden())
	require.NoError(t, expect.Locator(open).ToBeFocused())
}
