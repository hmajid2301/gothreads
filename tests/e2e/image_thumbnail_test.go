package e2e

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EImage_WardrobeLoadsThumbnails(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("image-thumbnails@example.com"))
	name := fmt.Sprintf("Thumbnail Coat %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator("#item-photo ~ form input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "coat.png", MimeType: "image/png", Buffer: largeNoisyPNG(1200, 1500)},
	}))
	editImg := page.Locator("#item-photo img").First()
	require.NoError(t, expect.Locator(editImg).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/[^?]+$`)))
	original, err := editImg.GetAttribute("src")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+"/wardrobe")
	card := page.Locator(fmt.Sprintf("#wardrobe-grid img[alt='%s']", name))
	require.NoError(t, expect.Locator(card).ToHaveAttribute("src", original+"?w=480"))

	requireThumbnail(t, page, original, 1200)
}

func TestE2EImage_OutfitPhotosLoadThumbnails(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("image-outfit-thumbnails@example.com"))
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	itemName := "Outfit Thumb Shirt " + suffix
	outfitName := "Outfit Thumb Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, page.Locator("#outfit-photos input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "me.png", MimeType: "image/png", Buffer: largeNoisyPNG(1200, 1500)},
	}))
	detailImg := page.Locator(fmt.Sprintf("#outfit-photos img[alt='%s']", outfitName))
	require.NoError(t, expect.Locator(detailImg).ToHaveAttribute("src", regexp.MustCompile(`^/images/[^?]+\?w=480$`)))
	thumb, err := detailImg.GetAttribute("src")
	require.NoError(t, err)
	original := strings.TrimSuffix(thumb, "?w=480")

	gotoAndWait(t, page, webappURL+"/outfits")
	cover := page.Locator(fmt.Sprintf("a[href='%s'] img", href))
	require.NoError(t, expect.Locator(cover).ToHaveAttribute("src", thumb), "the grid cover must use the thumbnail")

	requireThumbnail(t, page, original, 1200)
}

func TestE2EImage_OutfitDetailPhotoFullSizeOnClick(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, fmt.Sprintf("image-outfit-lightbox-%d@example.com", time.Now().UnixNano()))
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	itemName, outfitName := "Lightbox Shirt "+suffix, "Lightbox Fit "+suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)
	openOutfit(t, page, outfitName)
	require.NoError(t, page.Locator("#outfit-photos input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "me.png", MimeType: "image/png", Buffer: largeNoisyPNG(1200, 1500)},
	}))
	youInThis := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "View full size photo"}).Last()
	require.NoError(t, expect.Locator(youInThis.Locator("img")).ToHaveAttribute("src", regexp.MustCompile(`^/images/[^?]+\?w=480$`)))
	thumb, err := youInThis.Locator("img").GetAttribute("src")
	require.NoError(t, err)
	original := strings.TrimSuffix(thumb, "?w=480")

	fullSizeRequested := trackRequestSuffix(page, original)
	gotoAndWait(t, page, page.URL())
	waitForAlpine(t, page)
	cover := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "View full size photo"}).First()
	require.NoError(t, expect.Locator(cover.Locator("img")).ToHaveAttribute("src", thumb))
	require.NoError(t, page.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateNetworkidle}))
	require.False(t, fullSizeRequested(), "full-size photo must not load before the click")

	require.NoError(t, cover.Click())
	lightbox := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Outfit photo"})
	require.NoError(t, expect.Locator(lightbox.Locator("img")).ToHaveAttribute("src", original))
	require.Eventually(t, fullSizeRequested, 5*time.Second, 50*time.Millisecond)
	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(lightbox).ToBeHidden())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "View full size photo"}).Last().Click())
	require.NoError(t, expect.Locator(lightbox.Locator("img")).ToHaveAttribute("src", original))
	require.NoError(t, lightbox.Click())
	require.NoError(t, expect.Locator(lightbox).ToBeHidden())
}

// requireThumbnail checks that ?w=480 serves a small resized image, that the original stays available, and that the stored thumbnail is reused.
func requireThumbnail(t *testing.T, page playwright.Page, original string, originalWidth int) {
	t.Helper()
	thumb := original + "?w=480"
	full, fullType := fetchImage(t, page, original)
	small, smallType := fetchImage(t, page, thumb)

	fullCfg, _, err := image.DecodeConfig(bytes.NewReader(full))
	require.NoError(t, err)
	smallCfg, _, err := image.DecodeConfig(bytes.NewReader(small))
	require.NoError(t, err)
	require.Equal(t, originalWidth, fullCfg.Width)
	require.Equal(t, "image/png", fullType, "the original is still served in full")
	require.Equal(t, 480, smallCfg.Width)
	require.Equal(t, "image/jpeg", smallType, "an opaque photo gets a jpeg thumbnail")
	require.Less(t, len(small)*4, len(full), "thumbnail should be far fewer bytes than the original")

	again, _ := fetchImage(t, page, thumb)
	require.True(t, bytes.Equal(small, again), "stored thumbnail is served on the next request")
}

func fetchImage(t *testing.T, page playwright.Page, src string) ([]byte, string) {
	t.Helper()
	resp, err := page.Request().Get(webappURL + src)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	contentType := resp.Headers()["content-type"]
	require.True(t, strings.HasPrefix(contentType, "image/"), contentType)
	body, err := resp.Body()
	require.NoError(t, err)
	return body, contentType
}

func largeNoisyPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(2463534242)
	for y := range h {
		for x := range w {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			img.Set(x, y, color.RGBA{R: uint8(seed), G: uint8(seed >> 8), B: uint8(seed >> 16), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
