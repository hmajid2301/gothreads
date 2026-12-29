package e2e

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobeBulkPhotoBackgroundReview(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("bulk-photo-backgrounds@example.com")
	page := setupTestWithLogin(t, email)
	seedItemIDs(t, email, "cardigan")
	createItemViaAPI(t, page, "Merino Crewneck", "Tops")
	btn := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, btn("Select").Click())
	require.NoError(t, page.GetByLabel("Select White Shawl-Collar Cardigan").Check())
	require.NoError(t, page.GetByLabel("Select Merino Crewneck").Check())
	require.NoError(t, btn("Remove backgrounds").Click())
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(toast).ToContainText("1 skipped"))
	require.NoError(t, toast.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Review cut-outs"}).Click())
	review := page.Locator("#photo-background-review")
	require.NoError(t, expect.Locator(review.GetByRole("img")).ToHaveCount(2))
	require.NoError(t, expect.Locator(review).ToContainText("White Shawl-Collar Cardigan"))
	require.NoError(t, expect.Locator(review).Not().ToContainText("Merino Crewneck"))

	gotoAndWait(t, page, webappURL+"/wardrobe")
	reviewLink := page.Locator("#background-review-link").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Review cut-outs"})
	require.NoError(t, reviewLink.Click())
	require.NoError(t, expect.Locator(review.GetByRole("img")).ToHaveCount(2))
	page.OnDialog(func(d playwright.Dialog) { _ = d.Accept() })
	require.NoError(t, btn("Undo all").Click())
	require.NoError(t, expect.Locator(review.GetByRole("img")).ToHaveCount(0))

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, expect.Locator(page.Locator("#background-review-link").GetByRole("link")).ToHaveCount(0))
}

func TestE2EWardrobeBulkEdit(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("bulk-edit@example.com"))
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	for _, name := range []string{"Bulk Tee", "Bulk Shirt", "Bulk Jeans"} {
		createItemViaAPI(t, page, name, "Tops")
	}
	btn := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	var err error
	grid := page.Locator("#wardrobe-grid")
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, btn("Select").Click())
	require.NoError(t, page.GetByLabel("Select Bulk Tee").Check())
	require.NoError(t, expect.Locator(page.Locator("#bulk-items")).ToContainText("1 selected"))

	require.NoError(t, btn("Seasons…").Click())
	require.NoError(t, page.Locator("#bulk-items").GetByLabel("Winter").Check())
	require.NoError(t, btn("Add seasons").Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Added seasons to 1 item"))
	require.NoError(t, expect.Locator(page.Locator("#bulk-items")).ToContainText("0 selected"))

	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, page.Locator(`details[data-facet="season"] summary`).Click())
	require.NoError(t, page.Locator("#wardrobe-filters label").Filter(playwright.LocatorFilterOptions{Has: page.Locator("input[name=season][value=winter]")}).Click())
	require.NoError(t, expect.Locator(grid).ToContainText("Bulk Tee"))
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Bulk Shirt"))
	require.NoError(t, page.Locator("#wardrobe-filters label").Filter(playwright.LocatorFilterOptions{Has: page.Locator("input[name=season][value='']")}).Click())
	require.NoError(t, expect.Locator(grid).ToContainText("Bulk Shirt"))

	require.NoError(t, btn("Select").Click())
	require.NoError(t, page.GetByLabel("Select Bulk Shirt").Check())
	require.NoError(t, page.GetByLabel("Select Bulk Jeans").Check())
	require.NoError(t, btn("Category…").Click())
	_, err = page.Locator("#bulk-items select[name=category]").SelectOption(playwright.SelectOptionValues{Values: &[]string{"Bottoms"}})
	require.NoError(t, err)
	require.NoError(t, btn("Move").Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Moved 2 items"))

	require.NoError(t, btn("Select all shown").Click())
	require.NoError(t, expect.Locator(page.Locator("#bulk-items")).ToContainText("3 selected"))
	require.NoError(t, btn("Archive…").Click())
	require.NoError(t, btn("Archive").Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Archived 3 items"))
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Bulk"))

	gotoAndWait(t, page, webappURL+"/wardrobe?archived=1")
	require.NoError(t, btn("Select").Click())
	require.NoError(t, page.GetByLabel("Select Bulk Jeans").Check())
	require.NoError(t, btn("Delete").Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Deleted 1 item"))
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Bulk Jeans"))
	require.NoError(t, expect.Locator(grid).ToContainText("Bulk Shirt"))
}
