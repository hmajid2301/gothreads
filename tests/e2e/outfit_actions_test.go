package e2e

import (
	"fmt"
	"testing"
	"time"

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

func TestE2EOutfitWearStates(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-wear-states@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "States Shirt " + suffix
	outfitName := "States Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)
	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, webappURL+href)
	wear := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wear this outfit"})
	wearToday := wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})

	t.Run("wear today shows the receipt and undo takes it back", func(t *testing.T) {
		require.NoError(t, wearToday.Click())

		require.NoError(t, expect.Locator(wear.GetByText("✓ Worn today")).ToBeVisible())
		require.NoError(t, expect.Locator(wear.GetByText("📷 Add a photo")).ToBeVisible())
		require.NoError(t, expect.Locator(wearToday).ToHaveCount(0))

		require.NoError(t, wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())

		require.NoError(t, expect.Locator(wearToday).ToBeVisible())
		require.NoError(t, expect.Locator(wear.GetByText("✓ Worn today")).ToHaveCount(0))
	})

	t.Run("a planned day offers move and wear today instead", func(t *testing.T) {
		planned := time.Now().AddDate(0, 0, 5)
		moved := planned.AddDate(0, 0, 1)

		require.NoError(t, wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan a day"}).Click())
		require.NoError(t, wear.GetByLabel("Plan for date").Fill(planned.Format(time.DateOnly)))
		require.NoError(t, wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)}).Click())

		move := wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("📅 %s · Move", planned.Format("Mon 2 Jan"))})
		require.NoError(t, expect.Locator(move).ToBeVisible())
		instead := wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today instead"})
		require.NoError(t, expect.Locator(instead).ToBeVisible())

		require.NoError(t, move.Click())
		require.NoError(t, wear.GetByLabel("Move to date").Fill(moved.Format(time.DateOnly)))
		require.NoError(t, wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Move", Exact: playwright.Bool(true)}).Click())
		require.NoError(t, expect.Locator(wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("📅 %s · Move", moved.Format("Mon 2 Jan"))})).ToBeVisible())

		require.NoError(t, instead.Click())
		require.NoError(t, expect.Locator(wear.GetByText("✓ Worn today")).ToBeVisible())
		require.NoError(t, expect.Locator(wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today instead"})).ToHaveCount(0))
	})
}

func TestE2EOutfitUndoKeepsTodaysPlan(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("outfit-undo-plan@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Planned Commute", "chambray", "dark-jeans", "boots")
	planPastDay(t, email, "Planned Commute", utcDay(0))
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator("a[href^='/outfits/']:has-text('Planned Commute')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	wear := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wear this outfit"})
	wearToday := wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})

	require.NoError(t, wearToday.Click())
	require.NoError(t, expect.Locator(wear.GetByText("✓ Worn today")).ToBeVisible())

	require.NoError(t, wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Back to planned"))
	require.NoError(t, expect.Locator(wearToday).ToBeVisible())
	require.NoError(t, expect.Locator(wear.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "· Move"})).ToBeVisible())
}
