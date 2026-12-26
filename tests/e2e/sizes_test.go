package e2e

import (
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESizesAutosave(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sizes-autosave@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/sizes?step=done")

	require.NoError(t, page.Locator("label:has(#size-tops-m)").Click())
	require.NoError(t, expect.Locator(page.Locator("#size-row-tops-saved")).ToBeVisible())

	require.NoError(t, page.Locator("#size-bottoms-waist-up").Click())
	require.NoError(t, expect.Locator(page.Locator("#size-row-bottoms-saved")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#size-row-bottoms")).Not().ToContainText("Keep"))

	require.NoError(t, page.Locator("#measurement-chest").Fill("100"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest-status")).ToContainText("Saved"))
	require.NoError(t, expect.Locator(page.Locator("#measure-progress-upper")).ToHaveText("1 of 4"))

	gotoAndWait(t, page, webappURL+"/sizes?step=done")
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
	gotoAndWait(t, page, webappURL+"/sizes?step=done")

	require.NoError(t, page.Locator("label:has(#size-tops-l)").Click())
	require.NoError(t, page.Locator("label:has(#size-shirts-41)").Click())
	_, err := page.Locator("#size-shoes-more").SelectOption(playwright.SelectOptionValues{Values: &[]string{"12"}})
	require.NoError(t, err)
	require.NoError(t, page.Locator("#measurement-chest").Fill("100"))
	require.NoError(t, page.Locator("#measurement-shoulder").Fill("46"))
	require.NoError(t, expect.Locator(page.Locator("#size-row-shoes-saved")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#measurement-shoulder-status")).ToContainText("Saved"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest-status")).ToContainText("Saved"))

	gotoAndWait(t, page, webappURL+"/sizes?step=done")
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
	gotoAndWait(t, page, webappURL+"/sizes?step=done")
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
	fitsWidth := `() => document.documentElement.scrollWidth <= document.documentElement.clientWidth`

	gotoAndWait(t, page, webappURL+"/sizes?step=done")
	fits, err := page.Evaluate(fitsWidth)
	require.NoError(t, err)
	require.Equal(t, true, fits)
	require.NoError(t, expect.Locator(page.Locator("#sizes-units")).ToBeInViewport())

	for _, step := range []string{"1", "3", "5", "6"} {
		gotoAndWait(t, page, webappURL+"/sizes?step="+step)
		fits, err = page.Evaluate(fitsWidth)
		require.NoError(t, err)
		require.Equalf(t, true, fits, "step %s overflows", step)
	}
}

func TestE2ESizesFirstRun(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sizes-first-run@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	progress := page.Locator("#setup-progress")

	gotoAndWait(t, page, webappURL+"/sizes")
	require.NoError(t, expect.Locator(progress).ToHaveText("1 of 6 · Sizes"))
	require.NoError(t, expect.Locator(page.Locator("#setup-tops-m")).ToBeChecked())

	require.NoError(t, page.Locator("label:has(#setup-tops-l)").Click())
	require.NoError(t, page.Locator("#setup-next").Click())
	require.NoError(t, expect.Locator(progress).ToHaveText("2 of 6 · Sizes"))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/sizes\?step=2$`)))
	require.NoError(t, expect.Locator(page.Locator("#sizes-setup")).ToContainText("Tops L"))

	require.NoError(t, page.Locator("#setup-skip").Click())
	require.NoError(t, expect.Locator(progress).ToHaveText("3 of 6 · Sizes"))

	require.NoError(t, page.Locator("#setup-bottoms-waist-up").Click())
	require.NoError(t, page.Locator("#setup-bottoms-waist-up").Click())
	require.NoError(t, expect.Locator(page.Locator("#setup-bottoms-waist")).ToHaveText("34"))
	require.NoError(t, page.Locator("#setup-next").Click())
	require.NoError(t, expect.Locator(progress).ToHaveText("4 of 6 · Sizes"))
	require.NoError(t, expect.Locator(page.Locator("#sizes-setup")).ToContainText("Jeans & trousers 34/32"))

	require.NoError(t, page.Locator("#setup-back").Click())
	require.NoError(t, expect.Locator(progress).ToHaveText("3 of 6 · Sizes"))
	require.NoError(t, expect.Locator(page.Locator("#sizes-setup")).ToContainText("Saved: 34/32"))

	gotoAndWait(t, page, webappURL+"/sizes?step=5")
	require.NoError(t, page.Locator("#setup-skip").Click())
	require.NoError(t, expect.Locator(progress).ToHaveText("6 of 6 · Sizes"))
	require.NoError(t, page.Locator("#measurement-chest").Fill("100"))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest-status")).ToContainText("Saved"))

	require.NoError(t, page.Locator("#setup-finish").Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/sizes\?step=done$`)))
	require.NoError(t, expect.Locator(page.Locator("#size-tops-l")).ToBeChecked())
	require.NoError(t, expect.Locator(page.Locator("#size-row-bottoms")).ToContainText("34"))
	require.NoError(t, expect.Locator(page.Locator("#size-row-shirts input:checked")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#measurement-chest")).ToHaveValue("100"))

	gotoAndWait(t, page, webappURL+"/sizes")
	require.NoError(t, expect.Locator(page.Locator("#sizes-setup")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#sizes-mine")).ToBeVisible())
}
