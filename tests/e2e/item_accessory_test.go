package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AccessoryTypeAndMaterial(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "item-accessory@example.com")
	createItemViaAPI(t, page, "Leather Thing", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Leather Thing')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	accessoryType := page.GetByLabel("Accessory type")
	require.NoError(t, expect.Locator(accessoryType).ToBeHidden(), "only accessories have a subtype")

	_, err = page.Locator("select[name='category']").SelectOption(playwright.SelectOptionValues{Values: &[]string{"Accessories"}})
	require.NoError(t, err)
	require.NoError(t, expect.Locator(accessoryType).ToBeVisible())
	_, err = accessoryType.SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Belt"}})
	require.NoError(t, err)
	require.NoError(t, page.GetByLabel("Material 1", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Leather"))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText("Belt"))
	require.NoError(t, expect.Locator(body).ToContainText("Leather"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("#wardrobe-grid a[href='%s']", href))).ToContainText("Belt"))
}

func TestE2EItem_MaterialParts(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "item-material-parts@example.com")
	createItemViaAPI(t, page, "Wool Coat", "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Wool Coat')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	partField := page.GetByLabel("Material 1 part", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(partField).ToBeHidden(), "part field is opt-in")

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ Add material parts", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(partField).ToBeVisible())
	require.NoError(t, partField.Fill("Outer"))
	require.NoError(t, page.GetByLabel("Material 1", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Cotton"))
	require.NoError(t, page.GetByLabel("Material 1 percent").Fill("60"))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ Add material", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.GetByLabel("Material 2 part", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Lining"))
	require.NoError(t, page.GetByLabel("Material 2", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Fleece"))
	require.NoError(t, page.GetByLabel("Material 2 percent").Fill("100"))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText("Outer: 60% Cotton"))
	require.NoError(t, expect.Locator(body).ToContainText("Lining: 100% Fleece"))

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ Add material parts", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.GetByLabel("Material 1 part", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})).ToHaveValue("Outer"))
	require.NoError(t, expect.Locator(page.GetByLabel("Material 2 part", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})).ToHaveValue("Lining"))
}

func TestE2EItem_Materials(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "item-materials@example.com")
	createItemViaAPI(t, page, "Biker Jacket", "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Biker Jacket')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	addMaterial := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ Add material", Exact: playwright.Bool(true)})
	rows := []struct{ name, percent string }{{"Polyester", "70"}, {"Elastane", "20"}, {"Cowhide leather", "10"}}
	for i, row := range rows {
		if i > 0 {
			require.NoError(t, addMaterial.Click())
		}
		label := fmt.Sprintf("Material %d", i+1)
		require.NoError(t, page.GetByLabel(label, playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(row.name))
		require.NoError(t, page.GetByLabel(label+" percent").Fill(row.percent))
	}

	overWarning := page.GetByText("Percentages add up to more than 100%", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})
	require.NoError(t, page.GetByLabel("Material 3 percent").Fill("20"))
	require.NoError(t, expect.Locator(overWarning).ToBeVisible())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("add up to more than 100%"))

	require.NoError(t, page.GetByLabel("Material 3 percent").Fill("10"))
	require.NoError(t, expect.Locator(overWarning).ToBeHidden())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))

	materials := page.Locator("li", playwright.PageLocatorOptions{HasText: "%"})
	require.NoError(t, expect.Locator(materials).ToHaveText([]string{"70% Polyester", "20% Elastane", "10% Cowhide leather"}))

	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove material 2"}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, page.WaitForURL(webappURL+href))
	require.NoError(t, expect.Locator(materials).ToHaveText([]string{"70% Polyester", "10% Cowhide leather"}))
}
