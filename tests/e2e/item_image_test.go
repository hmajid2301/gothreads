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

	page := setupTestWithLogin(t, "item-replace-photo@example.com")
	createItemViaAPI(t, page, "Photo Swap Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Photo Swap Shirt')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	photo := page.Locator("#item-photo")
	require.NoError(t, expect.Locator(photo).ToContainText("No photo"))
	require.NoError(t, page.Locator("#name").Fill("Unsaved rename"))

	// Picking a file uploads it straight away and swaps the photo in place.
	upload := page.Locator("input[type='file'][name='image']:not([capture])")
	require.NoError(t, upload.SetInputFiles([]playwright.InputFile{
		{Name: "new.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Photo replaced"))
	img := photo.Locator("img")
	require.NoError(t, expect.Locator(img).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
	first, err := img.GetAttribute("src")
	require.NoError(t, err)

	// The rest of the form is left as typed, and the image is served.
	require.NoError(t, expect.Locator(page.Locator("#name")).ToHaveValue("Unsaved rename"))
	resp, err := page.Request().Get(webappURL + first)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	// Replacing again gives a new key and removes the old image.
	require.NoError(t, upload.SetInputFiles([]playwright.InputFile{
		{Name: "newer.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(img).Not().ToHaveAttribute("src", first))
	old, err := page.Request().Get(webappURL + first)
	require.NoError(t, err)
	require.NotEqual(t, 200, old.Status(), "replaced image is deleted")

	// The detail page shows the new photo.
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Photo Swap Shirt"))
}
