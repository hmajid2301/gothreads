package e2e

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemInWash(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("in-wash@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	button := func(name string) playwright.Locator {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	grid := page.Locator("#wardrobe-grid")
	openItem := func() {
		gotoAndWait(t, page, webappURL+"/wardrobe?q=Graphic+Cat+Tee")
		require.NoError(t, grid.GetByText("Graphic Cat Tee", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
		require.NoError(t, expect.Locator(page.Locator("#item-wash")).ToBeVisible())
	}

	openItem()
	require.NoError(t, button("Put in wash").Click())
	require.NoError(t, expect.Locator(button("Mark washed")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#laundry-status")).ToContainText("In the wash"))

	gotoAndWait(t, page, webappURL+"/wardrobe?wash=1")
	require.NoError(t, expect.Locator(grid.Locator("a")).ToHaveCount(1))
	require.NoError(t, expect.Locator(grid).ToContainText("Graphic Cat Tee"))
	require.NoError(t, expect.Locator(grid).ToContainText("in the wash"))

	gotoAndWait(t, page, webappURL+"/wardrobe?due=1")
	require.NoError(t, expect.Locator(grid.Locator("a").First()).ToContainText("Graphic Cat Tee"))

	openItem()
	require.NoError(t, button("Mark washed").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Marked as washed"))
	gotoAndWait(t, page, webappURL+"/wardrobe?wash=1")
	require.NoError(t, expect.Locator(grid).Not().ToContainText("Graphic Cat Tee"))
}
