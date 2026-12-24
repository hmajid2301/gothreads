package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_Clone(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Twin Shirt %s", uuid.Must(uuid.NewV7()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("item-clone@example.com"))
	createItemViaAPI(t, page, name, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#item-photo ~ form input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "shirt.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	img := page.Locator("#item-photo img").First()
	require.NoError(t, expect.Locator(img).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
	srcPhoto, err := img.GetAttribute("src")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+href)
	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Clone"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[^/]+/edit$`)))
	require.NotContains(t, page.URL(), href)
	require.NoError(t, expect.Locator(page.Locator("#name")).ToHaveValue(name + " (copy)"))
	require.NoError(t, expect.Locator(img).Not().ToHaveAttribute("src", srcPhoto))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	tile := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name))
	require.NoError(t, expect.Locator(tile).ToHaveCount(1))
	require.NoError(t, expect.Locator(tile.Locator("span:has-text('×2')")).ToBeVisible())
}
