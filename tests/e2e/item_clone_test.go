package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_Clone(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "item-clone@example.com")
	createItemViaAPI(t, page, "Twin Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Twin Shirt')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "shirt.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	img := page.Locator("#item-photo img")
	require.NoError(t, expect.Locator(img).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
	srcPhoto, err := img.GetAttribute("src")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Clone"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[^/]+/edit$`)))
	require.NotContains(t, page.URL(), href)
	require.NoError(t, expect.Locator(page.Locator("#name")).ToHaveValue("Twin Shirt (copy)"))
	require.NoError(t, expect.Locator(img).Not().ToHaveAttribute("src", srcPhoto))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Twin Shirt')")).ToHaveCount(2))
}
