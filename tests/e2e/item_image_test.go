package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_EditPhotoAfterBoostedNavigation(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-edit-photo-boost@example.com"))
	createItemViaAPI(t, page, "Boosted Photo Shirt", "Tops")
	href := openItemEdit(t, page, "Boosted Photo Shirt")
	require.NoError(t, page.Locator("#item-photo input[aria-label='Choose photos']").SetInputFiles([]playwright.InputFile{
		{Name: "cover.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(page.Locator("#item-photo img").First()).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, page.Locator(fmt.Sprintf("a[href='%s/edit']", href)).First().Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[^/]+/edit$`)))

	require.NoError(t, expect.Locator(page.Locator("h1")).ToHaveText("Edit Item"))
	img := page.Locator("#item-photo img").First()
	require.NoError(t, expect.Locator(img).ToBeVisible())
	require.NoError(t, expect.Locator(img).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
}

func openItemEdit(t *testing.T, page playwright.Page, name string) string {
	t.Helper()
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	return href
}
