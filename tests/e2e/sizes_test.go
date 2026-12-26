package e2e

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESizesAutosave(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sizes-autosave@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/sizes")

	require.NoError(t, page.Locator("label:has(#size-tops-m)").Click())
	require.NoError(t, expect.Locator(page.Locator("#size-row-tops-saved")).ToBeVisible())

	require.NoError(t, page.Locator("#size-bottoms-waist-up").Click())
	require.NoError(t, expect.Locator(page.Locator("#size-row-bottoms-saved")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#size-row-bottoms")).Not().ToContainText("Keep"))

	require.NoError(t, page.Locator("#measurement-chest").Fill("100"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest-status")).ToContainText("Saved"))
	require.NoError(t, expect.Locator(page.Locator("#measure-progress-upper")).ToHaveText("1 of 4"))

	gotoAndWait(t, page, webappURL+"/sizes")
	require.NoError(t, expect.Locator(page.Locator("#size-tops-m")).ToBeChecked())
	require.NoError(t, expect.Locator(page.Locator("#size-row-bottoms")).ToContainText("33"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest")).ToHaveValue("100"))

	require.NoError(t, page.Locator("#sizes-units").GetByText("in · lb").Click())
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest")).ToHaveValue("39.4"))
	require.NoError(t, expect.Locator(page.Locator("#sizes-units a[aria-current='page']")).ToHaveText("in · lb"))
}

func TestE2ESizesQuickSavesAcrossRows(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sizes-quick@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/sizes")

	require.NoError(t, page.Locator("label:has(#size-tops-l)").Click())
	require.NoError(t, page.Locator("label:has(#size-shirts-41)").Click())
	_, err := page.Locator("#size-shoes-more").SelectOption(playwright.SelectOptionValues{Values: &[]string{"12"}})
	require.NoError(t, err)
	require.NoError(t, page.Locator("#measurement-chest").Fill("100"))
	require.NoError(t, page.Locator("#measurement-shoulder").Fill("46"))
	require.NoError(t, expect.Locator(page.Locator("#size-row-shoes-saved")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#measurement-shoulder-status")).ToContainText("Saved"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest-status")).ToContainText("Saved"))

	gotoAndWait(t, page, webappURL+"/sizes")
	require.NoError(t, expect.Locator(page.Locator("#size-tops-l")).ToBeChecked())
	require.NoError(t, expect.Locator(page.Locator("#size-shirts-41")).ToBeChecked())
	require.NoError(t, expect.Locator(page.Locator("#size-shoes-12")).ToBeChecked())
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest")).ToHaveValue("100"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-shoulder")).ToHaveValue("46"))
}

func TestE2ESizesBrandException(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sizes-brand@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/sizes")
	row := page.Locator("#size-row-tops")

	require.NoError(t, row.GetByText("＋ brand exception").Click())
	require.NoError(t, row.GetByLabel("Brand").Fill("Uniqlo"))
	_, err := row.GetByLabel("Size", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)}).SelectOption(playwright.SelectOptionValues{Values: &[]string{"L"}})
	require.NoError(t, err)
	require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add"}).Click())
	require.NoError(t, expect.Locator(row).ToContainText("Uniqlo: L"))

	require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Uniqlo: L"}).Click())
	require.NoError(t, expect.Locator(row).Not().ToContainText("Uniqlo: L"))
}

func TestE2ESizesMobileFits(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sizes-mobile@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, webappURL+"/sizes")

	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= document.documentElement.clientWidth`)
	require.NoError(t, err)
	require.Equal(t, true, fits)
	require.NoError(t, expect.Locator(page.Locator("#sizes-units")).ToBeInViewport())
}
