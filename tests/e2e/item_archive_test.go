package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_ArchiveAndUnarchive(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Retired Jacket %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("item-archive@example.com"))
	createItemViaAPI(t, page, name, "Outerwear")
	card := wardrobeCard(page, name)
	toast := page.Locator("#toast-container")
	href := itemHref(t, page, name)

	gotoAndWait(t, page, webappURL+href)
	archiveFromItemPage(t, page, "Sold on Vinted")
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, expect.Locator(toast).ToContainText("Item archived"))
	require.NoError(t, expect.Locator(card).ToHaveCount(0))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Archived (1) →"}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe?archived=1", webappURL)))
	require.NoError(t, expect.Locator(card).ToHaveCount(1))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText(name))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText("Sold on Vinted"))
	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Unarchive"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Item restored to your wardrobe"))
	openItemMenu(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)})).ToBeVisible())

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(card).ToHaveCount(1))
}

func TestE2EItem_UndoArchive(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Undo Jacket %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("item-undo@example.com"))
	createItemViaAPI(t, page, name, "Outerwear")
	card := wardrobeCard(page, name)
	toast := page.Locator("#toast-container")
	href := itemHref(t, page, name)

	gotoAndWait(t, page, webappURL+href)
	archiveFromItemPage(t, page, "Too small")
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, expect.Locator(toast).ToContainText("Item archived"))
	require.NoError(t, expect.Locator(card).ToHaveCount(0))

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(card).ToHaveCount(1))
	require.NoError(t, expect.Locator(toast).ToContainText("Restored"))

	require.NoError(t, toast.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Open item"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText(name))
	require.NoError(t, expect.Locator(page.Locator("main")).Not().ToContainText("Too small"))
}

func TestE2EItem_UndoBulkArchive(t *testing.T) {
	t.Parallel()

	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	names := []string{"Undo Tee " + suffix, "Undo Shirt " + suffix}
	page := setupTestWithLogin(t, uniqueEmail("bulk-undo@example.com"))
	for _, name := range names {
		createItemViaAPI(t, page, name, "Tops")
	}
	btn := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, btn("Select").Click())
	for _, name := range names {
		require.NoError(t, page.GetByLabel("Select "+name).Check())
	}
	require.NoError(t, btn("Archive…").Click())
	require.NoError(t, btn("Archive").Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Archived 2 items"))
	for _, name := range names {
		require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToHaveCount(0))
	}

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Restored 2 items"))
	for _, name := range names {
		require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToHaveCount(1))
	}
}

func TestE2EItem_ArchiveFromInsightsGhosts(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Ghost Scarf %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("ghost-archive@example.com"))
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	createItemViaAPI(t, page, name, "Accessories")
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+"/insights")
	ghost := page.Locator("#closet-ghosts li").Filter(playwright.LocatorFilterOptions{HasText: name})
	require.NoError(t, ghost.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive"}).Click())

	require.NoError(t, expect.Locator(toast).ToContainText("Item archived"))
	require.NoError(t, expect.Locator(toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"})).ToBeVisible())
	require.Equal(t, webappURL+"/insights", page.URL())
	require.NoError(t, expect.Locator(ghost).ToHaveCount(0))
}

func TestE2EItem_ToastPausesOnHover(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Hover Coat %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("toast-hover@example.com"))
	createItemViaAPI(t, page, name, "Outerwear")
	toast := page.Locator("#toast-container [role=status]")
	href := itemHref(t, page, name)
	require.NoError(t, page.Clock().Install())

	gotoAndWait(t, page, webappURL+href)
	archiveFromItemPage(t, page, "")
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, expect.Locator(toast).ToContainText("Item archived"))
	waitForAlpine(t, page)

	require.NoError(t, toast.Hover())
	require.NoError(t, page.Clock().RunFor("00:09"))
	require.NoError(t, expect.Locator(toast).ToBeVisible())

	require.NoError(t, page.Mouse().Move(0, 0))
	require.NoError(t, page.Clock().RunFor("00:09"))
	require.NoError(t, expect.Locator(toast).ToHaveCount(0))
}

func TestE2EItem_ArchiveToastNotCachedOffline(t *testing.T) {
	t.Parallel()
	skipFirefoxOffline(t)

	name := fmt.Sprintf("Offline Parka %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLoginServiceWorker(t, uniqueEmail("archive-offline@example.com"))
	gotoAndWait(t, page, webappURL+"/")
	_, err := page.WaitForFunction(
		`() => 'serviceWorker' in navigator && navigator.serviceWorker.ready.then(() => true)`,
		nil,
		playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(15000)},
	)
	require.NoError(t, err, "service worker did not become ready")
	createItemViaAPI(t, page, name, "Outerwear")
	href := itemHref(t, page, name)
	_, err = page.WaitForFunction(
		fmt.Sprintf(`() => %s.then((c) => c.match(location.origin + "/wardrobe")).then((r) => !!r)`, openPagesCache),
		nil,
		playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(10000)},
	)
	require.NoError(t, err, "wardrobe should be cached before archiving")

	gotoAndWait(t, page, webappURL+href)
	archiveFromItemPage(t, page, "")
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Item archived"))

	cached, err := page.Evaluate(fmt.Sprintf(`() => %s
		.then((c) => c.match(location.origin + "/wardrobe"))
		.then((r) => (r ? r.text() : ""))`, openPagesCache))
	require.NoError(t, err)
	require.False(t, strings.Contains(cached.(string), "Item archived"), "cached wardrobe must not replay the flash toast")
}

func openItemMenu(t *testing.T, page playwright.Page) {
	t.Helper()

	waitForAlpine(t, page)
	trigger := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "More actions"})
	if expanded, _ := trigger.GetAttribute("aria-expanded"); expanded != "true" {
		require.NoError(t, trigger.Click())
	}
	require.NoError(t, expect.Locator(page.GetByRole("menu", playwright.PageGetByRoleOptions{Name: "More actions"})).ToBeVisible())
}

func archiveFromItemPage(t *testing.T, page playwright.Page, note string) {
	t.Helper()

	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	if note != "" {
		require.NoError(t, page.Locator(`textarea[name="note"]`).Fill(note))
	}
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
}

func wardrobeCard(page playwright.Page, name string) playwright.Locator {
	return page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name))
}

func itemHref(t *testing.T, page playwright.Page, name string) string {
	t.Helper()

	gotoAndWait(t, page, webappURL+"/wardrobe")
	href, err := wardrobeCard(page, name).First().GetAttribute("href")
	require.NoError(t, err)
	return href
}
