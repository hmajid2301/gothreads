package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestE2EWardrobe(t *testing.T) {
	t.Run("EmptyState", func(t *testing.T) {
		page := setupTestWithLogin(t)

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		err := expect.Locator(page.Locator("body")).ToContainText("Your wardrobe is empty")
		require.NoError(t, err)

		uploadBtn := page.Locator("button:has-text('Upload First Item')")
		count, err := uploadBtn.Count()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("OpenUploadModal", func(t *testing.T) {
		page := setupTestWithLogin(t)

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())
	})

	t.Run("ModalClosesOnCancel", func(t *testing.T) {
		page := setupTestWithLogin(t)

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())

		cancelBtn := page.Locator("button:has-text('Cancel')")
		require.NoError(t, cancelBtn.Click())

		require.NoError(t, expect.Locator(modal).ToBeHidden())
	})

	t.Run("ModalClosesOnEscape", func(t *testing.T) {
		page := setupTestWithLogin(t)

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())

		require.NoError(t, page.Keyboard().Press("Escape"))

		require.NoError(t, expect.Locator(modal).ToBeHidden())
	})

	t.Run("ItemDetailPage", func(t *testing.T) {
		// Seed an item directly via DB so we don't need AI/S3 for upload
		page := setupTestWithLogin(t)

		itemName := fmt.Sprintf("Test Jacket %d", time.Now().Unix())
		_, err := dbTest.Exec(`
			INSERT INTO items (id, user_id, name, category, created_at, updated_at)
			SELECT gen_random_uuid(), id, $1, 'Outerwear', now(), now()
			FROM users
			ORDER BY created_at DESC
			LIMIT 1
		`, itemName)
		require.NoError(t, err)

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(itemName))

		itemLink := page.Locator(fmt.Sprintf("a[href*='/items/']:has-text('%s')", itemName))
		require.NoError(t, itemLink.First().Click())

		require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("Item Details"))
		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(itemName))
	})

	t.Run("FilterChipsRender", func(t *testing.T) {
		page := setupTestWithLogin(t)

		_, err := dbTest.Exec(`
			INSERT INTO items (id, user_id, name, category, created_at, updated_at)
			SELECT gen_random_uuid(), id, 'Any Item', 'Tops', now(), now()
			FROM users
			ORDER BY created_at DESC
			LIMIT 1
		`)
		require.NoError(t, err)

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		topsChip := page.Locator("button:has-text('Tops')")
		require.NoError(t, expect.Locator(topsChip).ToBeVisible())

		allChip := page.Locator("button:has-text('All')")
		require.NoError(t, expect.Locator(allChip).ToBeVisible())
	})
}
