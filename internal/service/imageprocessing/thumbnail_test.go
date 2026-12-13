package imageprocessing_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/imageprocessing"
)

func TestUnitThumbnail(t *testing.T) {
	t.Parallel()

	webp, err := os.ReadFile(filepath.Join("testdata", "photo.webp"))
	require.NoError(t, err)

	tests := []struct {
		name        string
		data        []byte
		width       int
		wantResized bool
		wantSize    image.Point
	}{
		{name: "shrinks a png photo keeping aspect ratio", data: encodePNG(t, photoLike(1200, 1600)), width: 480, wantResized: true, wantSize: image.Pt(480, 640)},
		{name: "leaves a narrow image alone", data: encodePNG(t, createTestImage(300, 400)), width: 480},
		{name: "leaves an image exactly the target width alone", data: encodePNG(t, createTestImage(480, 100)), width: 480},
		{name: "shrinks a webp photo", data: webp, width: 480, wantResized: true, wantSize: webpThumbSize(t, webp)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, resized, err := imageprocessing.Thumbnail(tt.data, tt.width)
			require.NoError(t, err)
			assert.Equal(t, tt.wantResized, resized)
			if !tt.wantResized {
				assert.Nil(t, got.Data)
				return
			}
			assert.Equal(t, "image/jpeg", got.ContentType, "opaque photos get a jpeg thumbnail")
			decoded, err := jpeg.Decode(bytes.NewReader(got.Data))
			require.NoError(t, err)
			assert.Equal(t, tt.wantSize, decoded.Bounds().Size())
		})
	}

	t.Run("keeps transparency", func(t *testing.T) {
		t.Parallel()

		src := image.NewNRGBA(image.Rect(0, 0, 960, 960))
		got, _, err := imageprocessing.Thumbnail(encodePNG(t, src), 480)
		require.NoError(t, err)
		assert.Equal(t, "image/png", got.ContentType)
		decoded, err := png.Decode(bytes.NewReader(got.Data))
		require.NoError(t, err)
		_, _, _, a := decoded.At(10, 10).RGBA()
		assert.Zero(t, a)
	})

	t.Run("keeps the original when the thumbnail would be bigger", func(t *testing.T) {
		t.Parallel()

		flat := encodePNG(t, transparentBlocks(1600, 2000))
		got, resized, err := imageprocessing.Thumbnail(flat, 480)
		require.NoError(t, err)
		assert.False(t, resized)
		assert.Nil(t, got.Data)
	})

	t.Run("a large opaque photo becomes a small, fast thumbnail", func(t *testing.T) {
		t.Parallel()

		stored := encodePNG(t, photoLike(3024, 4032))
		start := time.Now()
		got, resized, err := imageprocessing.Thumbnail(stored, 480)
		elapsed := time.Since(start)
		require.NoError(t, err)
		require.True(t, resized)
		assert.Equal(t, "image/jpeg", got.ContentType)
		assert.Less(t, len(got.Data), 80*1024, "a 480px photo thumbnail should be tens of KB, not hundreds")
		assert.Less(t, elapsed, 3*time.Second, "thumbnail generation must not spend seconds on compression")
	})

	t.Run("rejects data that is not an image", func(t *testing.T) {
		t.Parallel()

		_, _, err := imageprocessing.Thumbnail([]byte("nope"), 480)
		assert.ErrorContains(t, err, "failed to decode image")
	})
}

func TestUnitThumbnailKey(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "items/u/abc.png.thumb480", imageprocessing.ThumbnailKey("items/u/abc.png", 480))
	assert.Equal(t, []string{"items/u/abc.png.thumb480", "items/u/abc.png.w480.png"}, imageprocessing.ThumbnailKeys("items/u/abc.png", 480),
		"deletes must also remove thumbnails cached under the legacy png key")
}

func photoLike(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(1)
	for y := range h {
		for x := range w {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			n := float64(int(seed%9) - 4)
			img.Set(x, y, color.RGBA{
				R: uint8(128 + 100*math.Sin(float64(x)/300) + n),
				G: uint8(128 + 100*math.Cos(float64(y)/250) + n),
				B: uint8(128 + 80*math.Sin(float64(x+y)/400) + n),
				A: 255,
			})
		}
	}
	return img
}

func transparentBlocks(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(((x/8)*37 + (y/8)*91) % 256)
			img.Set(x, y, color.NRGBA{v, v ^ 0x55, uint8(x / 8), uint8(254 - (x/8)%2)})
		}
	}
	return img
}

func webpThumbSize(t *testing.T, data []byte) image.Point {
	t.Helper()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Greater(t, cfg.Width, 480, "fixture must be wider than a thumbnail")
	return image.Pt(480, int(math.Round(float64(cfg.Height)*480/float64(cfg.Width))))
}
