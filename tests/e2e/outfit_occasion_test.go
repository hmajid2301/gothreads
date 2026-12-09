package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfits_OccasionFilter(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfits-occasion@example.com")
	// The e2e DB persists between runs, so names must be unique per run.
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Occasion Tee %s", suffix)
	dinner := fmt.Sprintf("Dinner %s", suffix)
	lazy := fmt.Sprintf("Lazy Day %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")

	createOutfitWithOccasion(t, page, dinner, teeName, "Date Night")
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Date Night"))
	createOutfitWithOccasion(t, page, lazy, teeName, "")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	list := page.Locator("#outfits-list")
	require.NoError(t, expect.Locator(list).ToContainText(dinner))
	require.NoError(t, expect.Locator(list).ToContainText(lazy))

	filters := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Filter by occasion"})
	require.NoError(t, filters.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Date Night"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits?occasion=Date+Night", webappURL)))
	require.NoError(t, expect.Locator(list).ToContainText(dinner))
	require.NoError(t, expect.Locator(list).Not().ToContainText(lazy))
	require.NoError(t, expect.Locator(filters.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Date Night"})).ToHaveAttribute("aria-current", "page"))

	require.NoError(t, filters.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "All"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
	require.NoError(t, expect.Locator(list).ToContainText(lazy))
}

func createOutfitWithOccasion(t *testing.T, page playwright.Page, name, itemName, occasion string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: itemName}).Click())
	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(name))
	if occasion != "" {
		_, err := page.GetByLabel("Occasion", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).SelectOption(playwright.SelectOptionValues{Labels: &[]string{occasion}})
		require.NoError(t, err)
	}
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Create Outfit"}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(name))
}
