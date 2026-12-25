package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECollections_CreateChecklistAndDelete(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("collections-create@example.com"))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	top, jeans, shoes := "Capsule Tee "+suffix, "Capsule Jeans "+suffix, "Capsule Shoes "+suffix
	createItemViaAPI(t, page, top, "Tops")
	createItemViaAPI(t, page, jeans, "Bottoms")
	createItemViaAPI(t, page, shoes, "Shoes")
	name := "Capsule " + suffix
	toast := page.Locator("#toast-container")

	createCollectionViaBulk(t, page, name, top, jeans, shoes)
	require.NoError(t, expect.Locator(page.Locator("h1")).ToHaveText(name))
	require.NoError(t, expect.Locator(page.Locator("[data-count-panel]")).ToContainText("1 outfit"))
	for _, group := range []string{"Tops", "Bottoms", "Shoes"} {
		require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("[data-slot-group=%q]", group))).ToBeVisible())
	}
	require.NoError(t, expect.Locator(page.Locator("#collection-body")).ToContainText(top))
	collectionURL := page.URL()

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, page.Locator(fmt.Sprintf("#wardrobe-grid a:has-text(%q)", top)).First().Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[0-9a-f-]+$`)))
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "More actions"}).Click())
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Collections…"}).Click())
	checkbox := page.Locator("#item-collections").GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: name})
	require.NoError(t, expect.Locator(checkbox).ToBeChecked())
	require.NoError(t, checkbox.Uncheck())
	require.NoError(t, expect.Locator(toast).ToContainText("Removed from " + name))
	require.NoError(t, expect.Locator(page.Locator("#item-collections").GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: name})).Not().ToBeChecked())

	gotoAndWait(t, page, collectionURL)
	body := page.Locator("#collection-body")
	require.NoError(t, expect.Locator(body).ToContainText(jeans))
	require.NoError(t, expect.Locator(body).Not().ToContainText(top))
	require.NoError(t, expect.Locator(page.Locator("[data-count-panel]")).ToContainText("0 outfits"))

	require.NoError(t, page.Locator("#collection-header").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "More actions"}).Click())
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Delete"}).Click())
	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Delete collection?"})
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Delete collection"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/collections$`)))
	require.NoError(t, expect.Locator(toast).ToContainText("Collection deleted"))
	require.NoError(t, expect.Locator(page.Locator("main")).Not().ToContainText(name))

	gotoAndWait(t, page, webappURL+"/wardrobe")
	grid := page.Locator("#wardrobe-grid")
	for _, item := range []string{top, jeans, shoes} {
		require.NoError(t, expect.Locator(grid).ToContainText(item))
	}
}

func TestE2ECollections_BuildAndShare(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("collections-share@example.com"))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	top, jeans, outside := "Share Tee "+suffix, "Share Jeans "+suffix, "Outside Tee "+suffix
	createItemViaAPI(t, page, top, "Tops")
	createItemViaAPI(t, page, jeans, "Bottoms")
	createItemViaAPI(t, page, outside, "Tops")
	createOutfitViaUI(t, page, "Private look "+suffix, top)
	name := "Shared capsule " + suffix

	createCollectionViaBulk(t, page, name, top, jeans)
	collectionURL := page.URL()

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Build an outfit"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/new\?collection=`)))
	waitForAlpine(t, page)
	chip := page.Locator("[data-only-collection]")
	require.NoError(t, expect.Locator(chip).ToContainText("Only: " + name))
	tops := builderRow(page, "Tops")
	require.NoError(t, tops.Locator("button[aria-expanded]").Click())
	require.NoError(t, expect.Locator(builderPickerItem(page, "Tops", top)).ToBeVisible())
	require.NoError(t, expect.Locator(builderPickerItem(page, "Tops", outside)).ToBeHidden())
	require.NoError(t, chip.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show all items"}).Click())
	require.NoError(t, expect.Locator(chip).ToBeHidden())
	require.NoError(t, expect.Locator(builderPickerItem(page, "Tops", outside)).ToBeVisible())

	gotoAndWait(t, page, collectionURL)
	_, err := page.Evaluate(`() => Object.defineProperty(navigator.clipboard, "writeText", { value: () => Promise.resolve() })`)
	require.NoError(t, err)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Share", Exact: playwright.Bool(true)}).Click())
	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Share this collection"})
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Create link", Exact: playwright.Bool(true)}).Click())
	link := dialog.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Share link"})
	require.NoError(t, expect.Locator(link).ToHaveValue(regexp.MustCompile(`/s/`)))
	shareURL, err := link.InputValue()
	require.NoError(t, err)

	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/collections/[0-9a-f-]+$`)))
	main := viewer.Locator("main")
	require.NoError(t, expect.Locator(main.Locator("h1")).ToHaveText(name))
	require.NoError(t, expect.Locator(main).ToContainText(top))
	require.NoError(t, expect.Locator(main).ToContainText(jeans))
	require.NoError(t, expect.Locator(main).Not().ToContainText(outside))
	require.NoError(t, expect.Locator(main).Not().ToContainText("Private look"))
	require.NoError(t, expect.Locator(viewer.Locator("a[href*='/outfits']")).ToHaveCount(0))
}

func TestE2ECollections_PreviewCard(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("collections-preview@example.com"))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	quiet, favourite := "Quiet Tee "+suffix, "Favourite Tee "+suffix
	jeans, shoes, belt := "Preview Jeans "+suffix, "Preview Shoes "+suffix, "Preview Belt "+suffix
	createItemViaAPI(t, page, quiet, "Tops")
	createItemWithBrandViaAPI(t, page, itemSeed{Name: favourite, Category: "Tops", Color: "navy"})
	createItemViaAPI(t, page, jeans, "Bottoms")
	createItemViaAPI(t, page, shoes, "Shoes")
	createItemWithBrandViaAPI(t, page, itemSeed{Name: belt, Category: "Accessories", Color: "red"})
	name := "Preview capsule " + suffix

	createCollectionViaBulk(t, page, name, quiet, favourite, jeans, shoes, belt)
	collectionURL := page.URL()
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("[data-collection-item]:has-text(%q) div.bg-swatch-soft-navy", favourite))).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#collection-body .card-tilt")).ToHaveCount(0))

	gotoAndWait(t, page, webappURL+"/wardrobe")
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a:has-text(%q)", favourite)).First().GetAttribute("href")
	require.NoError(t, err)
	logWears(t, page, href, 2)

	gotoAndWait(t, page, webappURL+"/collections")
	card := page.Locator("[data-collection-card]").Filter(playwright.LocatorFilterOptions{HasText: name})
	for _, item := range []string{favourite, jeans, shoes} {
		require.NoError(t, expect.Locator(card.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: item})).ToBeVisible())
	}
	require.NoError(t, expect.Locator(card.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: quiet})).ToHaveCount(0))
	require.NoError(t, expect.Locator(card.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: belt})).ToHaveCount(0))
	require.NoError(t, expect.Locator(card.Locator("[data-collection-count]")).ToHaveText("5 items"))
	require.NoError(t, expect.Locator(card.Locator("span.bg-swatch-navy")).ToHaveCount(1))
	require.NoError(t, expect.Locator(card.Locator("span.bg-swatch-red")).ToHaveCount(1))
	require.NoError(t, expect.Locator(card).Not().ToContainText("+"))
	require.NoError(t, expect.Locator(page.Locator("#collections-grid.card-tilt")).ToBeVisible())

	require.NoError(t, card.Click())
	require.NoError(t, page.WaitForURL(collectionURL))
}

func createCollectionViaBulk(t *testing.T, page playwright.Page, name string, items ...string) {
	t.Helper()

	gotoAndWait(t, page, webappURL+"/wardrobe")
	waitForAlpine(t, page)
	btn := func(label string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: label, Exact: playwright.Bool(true)})
	}
	require.NoError(t, btn("Select").Click())
	for _, item := range items {
		require.NoError(t, page.GetByLabel("Select "+item).Check())
	}
	require.NoError(t, btn("Add to collection…").Click())
	require.NoError(t, btn("New collection…").Click())
	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "New collection"})
	require.NoError(t, expect.Locator(dialog).ToContainText(fmt.Sprintf("Starts with %d items", len(items))))
	require.NoError(t, dialog.GetByLabel("Name").Fill(name))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Create collection"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/collections/[0-9a-f-]+$`)))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Collection created"))
}
