package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_ReplacePhoto(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-replace-photo@example.com"))
	createItemViaAPI(t, page, "Photo Swap Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Photo Swap Shirt')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	photo := page.Locator("#item-photo")
	require.NoError(t, expect.Locator(photo).ToContainText("No photo"))
	require.NoError(t, page.Locator("#name").Fill("Unsaved rename"))

	upload := page.Locator("#item-photo ~ form input[type='file'][name='image']:not([capture])")
	require.NoError(t, upload.SetInputFiles([]playwright.InputFile{
		{Name: "new.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Photo replaced"))
	img := photo.Locator("img").First()
	require.NoError(t, expect.Locator(img).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
	first, err := img.GetAttribute("src")
	require.NoError(t, err)

	require.NoError(t, expect.Locator(page.Locator("#name")).ToHaveValue("Unsaved rename"))
	resp, err := page.Request().Get(webappURL + first)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	require.NoError(t, upload.SetInputFiles([]playwright.InputFile{
		{Name: "newer.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(img).Not().ToHaveAttribute("src", first))
	second, err := img.GetAttribute("src")
	require.NoError(t, err)
	resp, err = page.Request().Get(fmt.Sprintf("%s%s", webappURL, second))
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status(), "new cover is available before background cleanup")

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Photo Swap Shirt"))
}

func TestE2EItem_EditPhotoAfterBoostedNavigation(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-edit-photo-boost@example.com"))
	createItemViaAPI(t, page, "Boosted Photo Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Boosted Photo Shirt')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	require.NoError(t, page.Locator("#item-photo ~ form input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "cover.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Photo replaced"))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, page.Locator(fmt.Sprintf("a[href='%s/edit']", href)).First().Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[^/]+/edit$`)))

	require.NoError(t, expect.Locator(page.Locator("h1")).ToHaveText("Edit Item"))
	img := page.Locator("#item-photo img").First()
	require.NoError(t, expect.Locator(img).ToBeVisible())
	require.NoError(t, expect.Locator(img).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
}
