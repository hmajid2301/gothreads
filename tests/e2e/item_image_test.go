package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AddSeveralPhotos(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-add-photos@example.com"))
	createItemViaAPI(t, page, "Multi Photo Overshirt", "Tops")
	openItemEdit(t, page, "Multi Photo Overshirt")

	photo := page.Locator("#item-photo")
	require.NoError(t, expect.Locator(photo).ToContainText("No photo"))
	require.NoError(t, page.Locator("#name").Fill("Unsaved rename"))

	require.NoError(t, photo.Locator("input[aria-label='Choose photos']").SetInputFiles([]playwright.InputFile{
		{Name: "front.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		{Name: "back.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		{Name: "label.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Adding 3 photos"))

	dock := page.Locator("#item-upload-queue-panel")
	for _, name := range []string{"front.png", "back.png", "label.png"} {
		require.NoError(t, expect.Locator(dock.Locator("li", playwright.LocatorLocatorOptions{HasText: name})).ToBeVisible())
	}
	require.NoError(t, expect.Locator(dock).ToContainText("3 photos added"))
	require.NoError(t, expect.Locator(dock.Locator("li", playwright.LocatorLocatorOptions{HasText: "Added to Multi Photo Overshirt"})).ToHaveCount(3))

	require.NoError(t, expect.Locator(photo.Locator("img").First()).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
	require.NoError(t, expect.Locator(photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show photo 3"})).ToBeVisible())
	require.NoError(t, expect.Locator(photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Make cover", Exact: playwright.Bool(false)})).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.Locator("#name")).ToHaveValue("Unsaved rename"))

	cover, err := photo.Locator("img").First().GetAttribute("src")
	require.NoError(t, err)
	resp, err := page.Request().Get(webappURL + cover)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
}

func TestE2EItem_PhotoMakeCoverAndDelete(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-photo-cover-delete@example.com"))
	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	createItemViaAPI(t, page, "Cover Swap Chinos", "Bottoms")
	openItemEdit(t, page, "Cover Swap Chinos")
	photo := page.Locator("#item-photo")

	require.NoError(t, photo.Locator("input[aria-label='Choose photos']").SetInputFiles([]playwright.InputFile{
		{Name: "front.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		{Name: "detail.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))
	makeCover := photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Make cover, photo 2"})
	require.NoError(t, expect.Locator(makeCover).ToBeVisible())
	mainImg := photo.Locator("img").First()
	oldCover, err := mainImg.GetAttribute("src")
	require.NoError(t, err)

	require.NoError(t, makeCover.Focus())
	require.NoError(t, page.Keyboard().Press("Enter"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Cover photo updated"))
	require.NoError(t, expect.Locator(mainImg).Not().ToHaveAttribute("src", oldCover))
	require.NoError(t, expect.Locator(photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show photo 2"}).Locator("img")).
		ToHaveAttribute("src", fmt.Sprintf("%s?w=480", oldCover)))

	require.NoError(t, photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Delete photo 2"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Photo removed"))
	require.NoError(t, expect.Locator(photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Delete photo 2"})).ToHaveCount(0))
	require.NoError(t, expect.Locator(photo.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show photo 2"})).ToHaveCount(0))
	require.NoError(t, expect.Locator(mainImg).Not().ToHaveAttribute("src", oldCover))
}

func TestE2EItem_PhotoKeepBackground(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-photo-keep-bg@example.com"))
	createItemViaAPI(t, page, "Keep Background Cardigan", "Outerwear")
	openItemEdit(t, page, "Keep Background Cardigan")
	photo := page.Locator("#item-photo")

	toggle := photo.GetByRole("switch", playwright.LocatorGetByRoleOptions{Name: "Keep background"})
	require.NoError(t, expect.Locator(toggle).ToHaveAttribute("aria-checked", "false"))
	require.NoError(t, toggle.Click())
	require.NoError(t, expect.Locator(toggle).ToHaveAttribute("aria-checked", "true"))
	require.NoError(t, expect.Locator(photo).ToContainText("exactly as taken"))

	require.NoError(t, photo.Locator("input[aria-label='Choose photos']").SetInputFiles([]playwright.InputFile{
		{Name: "as-taken.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
	}))

	row := page.Locator("#item-upload-queue-panel li", playwright.PageLocatorOptions{HasText: "as-taken.png"})
	require.NoError(t, expect.Locator(row).ToContainText("Added to Keep Background Cardigan, background kept"))
	require.NoError(t, expect.Locator(photo.Locator("img").First()).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/.+`)))
}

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
