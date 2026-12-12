package e2e

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EImage_HomeLoadsThumbnails(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "image-thumbnails@example.com")
	name := fmt.Sprintf("Thumbnail Coat %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator("input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "coat.png", MimeType: "image/png", Buffer: largeNoisyPNG(1200, 1500)},
	}))
	editImg := page.Locator("#item-photo img")
	require.NoError(t, expect.Locator(editImg).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/[^?]+$`)))
	original, err := editImg.GetAttribute("src")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+"/")
	thumb := original + "?w=480"
	card := page.Locator(fmt.Sprintf("img[alt='%s']", name))
	require.NoError(t, expect.Locator(card).ToHaveAttribute("src", thumb))

	full := fetchImage(t, page, original)
	small := fetchImage(t, page, thumb)

	fullCfg, err := png.DecodeConfig(bytes.NewReader(full))
	require.NoError(t, err)
	smallCfg, err := png.DecodeConfig(bytes.NewReader(small))
	require.NoError(t, err)
	require.Equal(t, 1200, fullCfg.Width)
	require.Equal(t, 480, smallCfg.Width)
	require.Less(t, len(small)*4, len(full), "thumbnail should be far fewer bytes than the original")

	require.True(t, bytes.Equal(small, fetchImage(t, page, thumb)), "stored thumbnail is served on the next request")
}

func fetchImage(t *testing.T, page playwright.Page, src string) []byte {
	t.Helper()
	resp, err := page.Request().Get(webappURL + src)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.True(t, strings.HasPrefix(resp.Headers()["content-type"], "image/png"))
	body, err := resp.Body()
	require.NoError(t, err)
	return body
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
