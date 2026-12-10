package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AddFromLink(t *testing.T) {
	page := setupTestWithLogin(t, "item-from-link@example.com")
	registerSmockerMocks(t, productPageMocks)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/from-link", webappURL))
	waitForAlpine(t, page)

	links := smockerURL("/products/oxford-shirt") + "\n" + smockerURL("/products/missing")
	require.NoError(t, page.Locator(`textarea[name="urls"]`).Fill(links))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())

	queue := page.Locator("#import-queue")
	failed := queue.Locator("article", playwright.LocatorLocatorOptions{HasText: "Couldn't read that page"})
	require.NoError(t, expect.Locator(failed).ToBeVisible())
	require.NoError(t, expect.Locator(failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Retry"})).ToBeVisible())

	name := queue.Locator(`input[name="name"]`)
	require.NoError(t, expect.Locator(name).ToHaveValue("Oxford Shirt"))
	require.NoError(t, expect.Locator(queue.Locator(`input[name="brand"]`)).ToHaveValue("Uniqlo"))
	require.NoError(t, expect.Locator(queue.Locator(`input[name="price"]`)).ToHaveValue("29.90"))
	for i, want := range []struct{ name, percent string }{{"Cotton", "98"}, {"Elastane", "2"}} {
		require.NoError(t, expect.Locator(queue.Locator(`input[name="material_name"]`).Nth(i)).ToHaveValue(want.name))
		require.NoError(t, expect.Locator(queue.Locator(`input[name="material_percent"]`).Nth(i)).ToHaveValue(want.percent))
	}

	require.NoError(t, failed.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove"}).Click())
	require.NoError(t, expect.Locator(failed).ToHaveCount(0))

	_, err := queue.Locator(`select[name="category"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"Bottoms"}})
	require.NoError(t, err)

	require.NoError(t, queue.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add item"}).Click())
	require.NoError(t, expect.Locator(queue).ToContainText("Item Added"))
	require.NoError(t, expect.Locator(queue).ToContainText("Oxford Shirt"))
}
