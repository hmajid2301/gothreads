package e2e

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestE2EWardrobe(t *testing.T) {
	t.Parallel()

	t.Run("EmptyState", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-empty@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		err := expect.Locator(page.Locator("body")).ToContainText("Your wardrobe is empty")
		require.NoError(t, err)

		uploadBtn := page.Locator("button:has-text('Upload First Item')")
		count, err := uploadBtn.Count()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("OpenUploadModal", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-modal@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())
	})

	t.Run("ModalClosesOnCancel", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-cancel@example.com")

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
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-escape@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())

		require.NoError(t, page.Keyboard().Press("Escape"))

		require.NoError(t, expect.Locator(modal).ToBeHidden())
	})

	t.Run("FilterChipsRender", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-filters@example.com")

		createItemViaAPI(t, page, "Test Tee", "Tops")
		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		topsChip := page.Locator("button:has-text('Tops')")
		require.NoError(t, expect.Locator(topsChip).ToBeVisible())

		allChip := page.Locator("button:has-text('All')")
		require.NoError(t, expect.Locator(allChip).ToBeVisible())
	})
}
