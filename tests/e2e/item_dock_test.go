package e2e

import (
	"fmt"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemDockWashButton(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-dock-wash@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	name := fmt.Sprintf("Oxford Shirt %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Tops")
	openDockItem(t, page, name)
	dock := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Actions"})
	laundry := page.Locator("#laundry-status")
	dockButton := func(label string) playwright.Locator {
		return dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: label, Exact: playwright.Bool(true)})
	}

	require.NoError(t, dockButton("Wear today").Click())
	require.NoError(t, expect.Locator(page.Locator("#item-sentence-wears")).ToHaveText("Worn once, today."))
	require.NoError(t, expect.Locator(laundry).ToContainText("Clean · "))
	require.NoError(t, expect.Locator(laundry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Already washed it"})).ToBeVisible())

	require.NoError(t, dockButton("Put in wash").Click())
	require.NoError(t, expect.Locator(dockButton("Mark washed")).ToBeVisible())
	require.NoError(t, expect.Locator(laundry).ToContainText("In the wash"))
	require.NoError(t, expect.Locator(laundry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Already washed it"})).ToHaveCount(0))

	require.NoError(t, dockButton("Mark washed").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Marked as washed"))
	require.NoError(t, expect.Locator(dockButton("Put in wash")).ToBeVisible())
	require.NoError(t, expect.Locator(laundry).ToContainText("Clean · "))
	require.NoError(t, expect.Locator(laundry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Already washed it"})).ToHaveCount(0))

	itemURL, err := url.Parse(page.URL())
	require.NoError(t, err)
	logWearOn(t, page, itemURL.Path, time.Now().UTC().AddDate(0, 0, -1))
	gotoAndWait(t, page, page.URL())
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("twice"))
	require.NoError(t, laundry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Already washed it"}).Click())
	require.NoError(t, expect.Locator(laundry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Already washed it"})).ToHaveCount(0))
	require.NoError(t, expect.Locator(dockButton("Put in wash")).ToBeVisible())
}

func TestE2EItemAddToWishlist(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-dock-wishlist@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	name := fmt.Sprintf("Navy Overshirt %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemWithBrandViaAPI(t, page, itemSeed{Name: name, Category: "Outerwear", Brand: "Arket"})
	openDockItem(t, page, name)

	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Add to wishlist"}).Click())
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(toast).ToContainText("Added to wishlist"))
	require.NoError(t, toast.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Open"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/wishlist$`)))
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText(fmt.Sprintf("Arket %s", name)))
}

func TestE2EItemNewOutfitPreselects(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-dock-outfit@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	name := fmt.Sprintf("Grey Chinos %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Bottoms")
	openDockItem(t, page, name)

	dock := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Actions"})
	require.NoError(t, dock.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "+ New outfit with this"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/new\?items=[0-9a-f-]+$`)))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(builderSlot(page, "Bottoms")).ToContainText(name))
}

func TestE2EItemMobileDockClearsDetails(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-dock-mobile@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	name := fmt.Sprintf("Linen Shirt %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Tops")
	openDockItem(t, page, name)

	dock := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Actions"})
	require.NoError(t, expect.Locator(dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today"})).ToBeInViewport())
	require.NoError(t, expect.Locator(dock.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "+ New outfit with this"})).ToBeHidden())

	_, err := page.Evaluate("() => window.scrollTo(0, document.body.scrollHeight)")
	require.NoError(t, err)
	details := page.Locator("details:has(> summary:text-is('Details'))")
	require.NoError(t, expect.Locator(details).ToBeInViewport())
	detailsBox, err := details.BoundingBox()
	require.NoError(t, err)
	dockBox, err := dock.BoundingBox()
	require.NoError(t, err)
	require.LessOrEqual(t, detailsBox.Y+detailsBox.Height, dockBox.Y, "the dock covers the end of Details")

	more := dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "More actions"})
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "false"))
	require.NoError(t, more.Click())
	menu := page.GetByRole("menu", playwright.PageGetByRoleOptions{Name: "More actions"})
	require.NoError(t, expect.Locator(menu).ToBeInViewport())
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "true"))
	require.NoError(t, expect.Locator(menu.GetByRole("menuitem", playwright.LocatorGetByRoleOptions{Name: "Add a copy"})).ToBeFocused())
	require.NoError(t, expect.Locator(menu.GetByRole("menuitem", playwright.LocatorGetByRoleOptions{Name: "Add to wishlist"})).ToBeVisible())

	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(menu).ToBeHidden())
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "false"))
	require.NoError(t, expect.Locator(more).ToBeFocused())
}

func openDockItem(t *testing.T, page playwright.Page, name string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, itemHref(t, page, name)))
	waitForAlpine(t, page)
}
