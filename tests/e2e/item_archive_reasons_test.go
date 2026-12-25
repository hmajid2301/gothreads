package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_ArchiveWithReasons(t *testing.T) {
	t.Parallel()

	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	sold, bare := fmt.Sprintf("Sold Jacket %s", suffix), fmt.Sprintf("Bare Scarf %s", suffix)
	page := setupTestWithLogin(t, uniqueEmail("archive-reasons@example.com"))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: sold, Category: "Outerwear", Price: "90.00", Currency: "GBP"})
	createItemViaAPI(t, page, bare, "Accessories")
	soldHref, bareHref := itemHref(t, page, sold), itemHref(t, page, bare)
	toast := page.Locator("#toast-container")
	leftOn := time.Now().UTC().Format(time.DateOnly)

	gotoAndWait(t, page, webappURL+bareHref)
	archiveFromItemPage(t, page, "")
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))

	gotoAndWait(t, page, webappURL+soldHref)
	dialog := openArchiveDialog(t, page, "Archive")
	require.NoError(t, archiveChip(dialog, "Sold").Click())
	require.NoError(t, expect.Locator(dialog.GetByText("Sale price")).ToBeVisible())
	require.NoError(t, dialog.Locator(`input[name="amount"]`).Fill("35"))
	require.NoError(t, archiveChip(dialog, "Doesn't fit").Click())
	require.NoError(t, dialog.Locator(`input[name="left_on"]`).Fill(leftOn))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, expect.Locator(toast).ToContainText("Item archived"))
	require.NoError(t, expect.Locator(toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"})).ToBeVisible())

	gotoAndWait(t, page, webappURL+"/wardrobe?archived=1")
	require.NoError(t, expect.Locator(wardrobeCard(page, sold)).ToContainText("Sold · £35"))
	require.NoError(t, expect.Locator(wardrobeCard(page, bare)).ToContainText("No reason"))
	require.NoError(t, page.Locator("#wardrobe-filters label").Filter(playwright.LocatorFilterOptions{Has: page.Locator(`input[name="dest"][value="sold"]`)}).Click())
	require.NoError(t, expect.Locator(wardrobeCard(page, bare)).ToHaveCount(0))
	require.NoError(t, expect.Locator(wardrobeCard(page, sold)).ToHaveCount(1))

	gotoAndWait(t, page, webappURL+"/insights/stats?range=30d")
	leaving := page.Locator("#leaving")
	require.NoError(t, expect.Locator(leaving).ToContainText("Leaving the wardrobe"))
	require.NoError(t, expect.Locator(leaving).ToContainText("2 items left"))
	require.NoError(t, expect.Locator(leaving).ToContainText("Recovered £35"))
	require.NoError(t, expect.Locator(leaving.Locator(`[data-leaving-dest="sold"]`)).ToContainText("1"))
	require.NoError(t, expect.Locator(leaving.Locator(`[data-leaving-dest="none"]`)).ToContainText("No destination"))
	require.NoError(t, expect.Locator(leaving.Locator(`[data-leaving-why="doesnt_fit"]`)).ToContainText("Doesn't fit"))
}

func TestE2EItem_ArchiveReturnedFillsPrice(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Return Shirt %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("archive-returned@example.com"))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: name, Category: "Tops", Price: "59.00", Currency: "GBP"})
	href := itemHref(t, page, name)
	amount := page.Locator(`[role="dialog"] input[name="amount"]`)

	gotoAndWait(t, page, webappURL+href)
	dialog := openArchiveDialog(t, page, "Archive")
	require.NoError(t, archiveChip(dialog, "Returned").Click())
	require.NoError(t, expect.Locator(dialog.GetByText("Refund")).ToBeVisible())
	require.NoError(t, expect.Locator(amount).ToHaveValue("59.00"))

	require.NoError(t, archiveChip(dialog, "Donated").Click())
	require.NoError(t, expect.Locator(amount).Not().ToBeVisible())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))

	gotoAndWait(t, page, webappURL+"/wardrobe?archived=1")
	require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToContainText("Donated"))
	require.NoError(t, expect.Locator(wardrobeCard(page, name)).Not().ToContainText("£"))
}

func TestE2EItem_EditArchiveDetails(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Edit Coat %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("archive-edit@example.com"))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: name, Category: "Outerwear", Price: "120.00", Currency: "GBP"})
	href := itemHref(t, page, name)
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+href)
	dialog := openArchiveDialog(t, page, "Archive")
	require.NoError(t, archiveChip(dialog, "Sold").Click())
	require.NoError(t, dialog.Locator(`input[name="amount"]`).Fill("40"))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("[data-archive-details]")).ToContainText("Sold · £40"))
	dialog = openArchiveDialog(t, page, "Edit archive details")
	require.NoError(t, expect.Locator(dialog.Locator(`input[name="destination"][value="sold"]`)).ToBeChecked())
	require.NoError(t, archiveChip(dialog, "Donated").Click())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())

	require.NoError(t, expect.Locator(toast).ToContainText("Archive details saved"))
	require.Equal(t, webappURL+href, page.URL())
	require.NoError(t, expect.Locator(page.Locator("[data-archive-details]")).ToContainText("Donated"))
	require.NoError(t, expect.Locator(page.Locator("[data-archive-details]")).Not().ToContainText("£40"))
}

func TestE2EItem_UndoArchiveWithReasons(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Undo Reasons Tee %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("archive-undo-reasons@example.com"))
	createItemViaAPI(t, page, name, "Tops")
	href := itemHref(t, page, name)
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+href)
	dialog := openArchiveDialog(t, page, "Archive")
	require.NoError(t, archiveChip(dialog, "Gave away").Click())
	require.NoError(t, archiveChip(dialog, "Not my style").Click())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))
	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Restored"))
	require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToHaveCount(1))

	gotoAndWait(t, page, webappURL+href)
	dialog = openArchiveDialog(t, page, "Archive")
	require.NoError(t, expect.Locator(dialog.Locator(`input[name="destination"]:checked`)).ToHaveCount(0))
	require.NoError(t, expect.Locator(dialog.Locator(`input[name="why"]:checked`)).ToHaveCount(0))
}

func TestE2EWardrobe_BulkArchiveWithReasons(t *testing.T) {
	t.Parallel()

	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	names := []string{"Bulk Gone Tee " + suffix, "Bulk Gone Shirt " + suffix}
	page := setupTestWithLogin(t, uniqueEmail("bulk-archive-reasons@example.com"))
	for _, name := range names {
		createItemViaAPI(t, page, name, "Tops")
	}
	btn := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	toast := page.Locator("#toast-container")
	bulk := page.Locator("#bulk-items")

	archiveSelected := func() {
		t.Helper()
		require.NoError(t, btn("Select").Click())
		for _, name := range names {
			require.NoError(t, page.GetByLabel("Select "+name).Check())
		}
		require.NoError(t, btn("Archive…").Click())
		require.NoError(t, archiveChip(bulk, "Donated").Click())
		require.NoError(t, btn("Archive").Click())
		require.NoError(t, expect.Locator(toast).ToContainText("Archived 2 items"))
	}

	gotoAndWait(t, page, webappURL+"/wardrobe")
	archiveSelected()
	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Restored 2 items"))
	for _, name := range names {
		require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToHaveCount(1))
	}

	gotoAndWait(t, page, webappURL+"/wardrobe")
	archiveSelected()
	gotoAndWait(t, page, webappURL+"/wardrobe?archived=1")
	for _, name := range names {
		require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToContainText("Donated"))
	}
}

func openArchiveDialog(t *testing.T, page playwright.Page, menuItem string) playwright.Locator {
	t.Helper()

	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: menuItem, Exact: playwright.Bool(true)}).Click())
	dialog := page.GetByRole("dialog")
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	return dialog
}

func archiveChip(scope playwright.Locator, label string) playwright.Locator {
	return scope.Locator("label").Filter(playwright.LocatorFilterOptions{HasText: label}).First()
}
