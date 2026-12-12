package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfits_TagFilter(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfits-tags@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Tag Tee %s", suffix)
	dinner := fmt.Sprintf("Dinner %s", suffix)
	lazy := fmt.Sprintf("Lazy Day %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")

	startOutfit(t, page, dinner, teeName)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ #date night", Exact: playwright.Bool(true)}).Click())
	tagInput := page.GetByLabel("Tags", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	require.NoError(t, tagInput.Fill("Rainy"))
	require.NoError(t, tagInput.Press("Enter"))
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove tag rainy"})).ToBeVisible())
	saveOutfit(t, page, "Create Outfit")
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText("#date night"))
	require.NoError(t, expect.Locator(body).ToContainText("#rainy"))
	detailURL := page.URL()

	startOutfit(t, page, lazy, teeName)
	saveOutfit(t, page, "Create Outfit")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	list := page.Locator("#outfits-list")
	require.NoError(t, expect.Locator(list).ToContainText(dinner))
	require.NoError(t, expect.Locator(list).ToContainText(lazy))

	filters := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Filter by tag"})
	dateNight := filters.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "#date night", Exact: playwright.Bool(true)})
	require.NoError(t, dateNight.Click())
	require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits?tag=date+night", webappURL)))
	require.NoError(t, expect.Locator(list).ToContainText(dinner))
	require.NoError(t, expect.Locator(list).Not().ToContainText(lazy))
	require.NoError(t, expect.Locator(dateNight).ToHaveAttribute("aria-current", "page"))

	gotoAndWait(t, page, detailURL)
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*/edit", webappURL)))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#outfit-details summary").Click())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove tag date night"})).ToBeVisible())
	removeRainy := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove tag rainy"})
	require.NoError(t, expect.Locator(removeRainy).ToBeVisible())
	require.NoError(t, removeRainy.Click())
	saveOutfit(t, page, "Save Changes")

	require.NoError(t, expect.Locator(body).ToContainText("#date night"))
	require.NoError(t, expect.Locator(body).Not().ToContainText("#rainy"))
}

func startOutfit(t *testing.T, page playwright.Page, name, itemName string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: itemName}).Click())
	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(name))
}

func saveOutfit(t *testing.T, page playwright.Page, button string) {
	t.Helper()

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: button}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
}
