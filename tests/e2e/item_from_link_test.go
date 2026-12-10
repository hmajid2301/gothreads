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

	urlInput := page.Locator(`input[name="url"]`)
	require.NoError(t, urlInput.Fill(smockerURL("/products/oxford-shirt")))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Fetch details"}).Click())

	name := page.Locator(`input[name="name"]`)
	require.NoError(t, expect.Locator(name).ToHaveValue("Oxford Shirt"))
	require.NoError(t, expect.Locator(page.Locator(`input[name="brand"]`)).ToHaveValue("Uniqlo"))
	require.NoError(t, expect.Locator(page.Locator(`input[name="price"]`)).ToHaveValue("29.90"))

	_, err := page.Locator(`select[name="category"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"Bottoms"}})
	require.NoError(t, err)

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Add item"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#import-result")).ToContainText("Item Added"))
	require.NoError(t, expect.Locator(page.Locator("#import-result")).ToContainText("Oxford Shirt"))
}
