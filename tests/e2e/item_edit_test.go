package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_EditPage(t *testing.T) {
	t.Parallel()

	t.Run("ShowsEditFormWithItemData", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "edit-page@example.com")

		itemName := "Edit Test Shirt"
		createItemViaAPI(t, page, itemName, "Tops")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		itemLink := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)

		gotoAndWait(t, page, webappURL+href)

		editBtn := page.Locator("a[href$='/edit']")
		require.NoError(t, expect.Locator(editBtn).ToBeVisible())
		require.NoError(t, editBtn.Click())

		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Edit Item"))

		nameInput := page.Locator("input[name='name']")
		require.NoError(t, expect.Locator(nameInput).ToHaveValue(itemName))
	})

	t.Run("ShowsAIBadgeWithSourceParam", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "edit-ai-badge@example.com")

		itemName := "AI Badge Shirt"
		createItemViaAPI(t, page, itemName, "Tops")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		itemLink := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)
		itemID := href[len("/items/"):]

		gotoAndWait(t, page, fmt.Sprintf("%s/items/%s/edit?source=ai", webappURL, itemID))

		aiBadge := page.Locator("text=AI analysed")
		require.NoError(t, expect.Locator(aiBadge).ToBeVisible())
	})

	t.Run("NoAIBadgeWithoutSourceParam", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "edit-no-ai@example.com")

		itemName := "No AI Shirt"
		createItemViaAPI(t, page, itemName, "Tops")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		itemLink := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)
		itemID := href[len("/items/"):]

		gotoAndWait(t, page, fmt.Sprintf("%s/items/%s/edit", webappURL, itemID))

		aiBadge := page.Locator("text=AI analysed")
		count, err := aiBadge.Count()
		require.NoError(t, err)
		require.Equal(t, 0, count)
	})

	t.Run("EditButtonLinksToEditPage", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "edit-button@example.com")

		itemName := "Button Link Shirt"
		createItemViaAPI(t, page, itemName, "Tops")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		itemLink := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)

		gotoAndWait(t, page, webappURL+href)

		editLink := page.Locator("a[href$='/edit']")
		editHref, err := editLink.GetAttribute("href")
		require.NoError(t, err)
		require.Contains(t, editHref, "/edit")
	})

	t.Run("DeleteItemFromEditPage", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "delete-edit@example.com")

		itemName := "Delete Edit Shirt"
		createItemViaAPI(t, page, itemName, "Tops")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		itemLink := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)
		itemID := href[len("/items/"):]

		gotoAndWait(t, page, fmt.Sprintf("%s/items/%s/edit", webappURL, itemID))

		page.On("dialog", func(dialog playwright.Dialog) {
			require.NoError(t, dialog.Accept())
		})

		deleteBtn := page.Locator("button[hx-delete]")
		require.NoError(t, expect.Locator(deleteBtn).ToBeVisible())
		require.NoError(t, deleteBtn.Click())

		require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL), playwright.PageWaitForURLOptions{
			Timeout: playwright.Float(10000),
		}))
	})

	t.Run("DeleteItemFromDetailPage", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "delete-detail@example.com")

		itemName := "Delete Detail Shirt"
		createItemViaAPI(t, page, itemName, "Tops")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(itemName))

		itemLink := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)

		gotoAndWait(t, page, webappURL+href)
		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(itemName))

		page.On("dialog", func(dialog playwright.Dialog) {
			require.NoError(t, dialog.Accept())
		})

		openItemMenu(t, page)
		deleteBtn := page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Delete"})
		require.NoError(t, expect.Locator(deleteBtn).ToBeVisible())
		require.NoError(t, deleteBtn.Click())

		require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText(itemName))
	})
}
