package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitActions(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-actions@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Actions Shirt " + suffix
	outfitName := "Actions Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)
	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)

	t.Run("desktop toolbar and primary", func(t *testing.T) {
		require.NoError(t, page.SetViewportSize(1440, 900))
		gotoAndWait(t, page, webappURL+href)

		toolbar := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Outfit actions"})
		edit := toolbar.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Edit outfit"})
		require.NoError(t, expect.Locator(edit).ToHaveText("Edit"))
		favourite := toolbar.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Favourite"})
		require.NoError(t, favourite.Click())
		require.NoError(t, expect.Locator(page.Locator("#outfit-favourite")).ToHaveAttribute("aria-pressed", "true"))
		require.NoError(t, expect.Locator(page.Locator("#outfit-favourite")).ToHaveText("Saved"))

		require.NoError(t, toolbar.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "More actions"}).Click())
		require.NoError(t, expect.Locator(page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Delete"})).ToBeVisible())
		require.NoError(t, page.Keyboard().Press("Escape"))

		wear := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wear this outfit"})
		require.NoError(t, expect.Locator(wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})).ToBeVisible())
		require.NoError(t, expect.Locator(wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan a day"})).ToHaveText("Plan a day"))
	})

	t.Run("phone dock sits above the tab bar", func(t *testing.T) {
		require.NoError(t, page.SetViewportSize(390, 844))
		gotoAndWait(t, page, webappURL+href)

		toolbar := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Outfit actions"})
		require.NoError(t, expect.Locator(toolbar.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Edit outfit"})).ToBeInViewport())

		dock := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wear this outfit"})
		require.NoError(t, expect.Locator(dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})).ToBeInViewport())
		plan := dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan a day"})
		require.NoError(t, expect.Locator(plan).ToBeInViewport())
		require.NoError(t, plan.Click())
		require.NoError(t, expect.Locator(dock.GetByLabel("Plan for date")).ToBeInViewport())

		dockBox, err := dock.BoundingBox()
		require.NoError(t, err)
		tabBox, err := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Main"}).BoundingBox()
		require.NoError(t, err)
		assert.LessOrEqual(t, dockBox.Y+dockBox.Height, tabBox.Y+1, "outfit dock sits above the tab bar")
	})
}
