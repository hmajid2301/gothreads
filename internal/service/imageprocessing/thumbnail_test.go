package imageprocessing_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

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
		{name: "shrinks a wide png keeping aspect ratio", data: encodePNG(t, createTestImage(1200, 1600)), width: 480, wantResized: true, wantSize: image.Pt(480, 640)},
		{name: "leaves a narrow image alone", data: encodePNG(t, createTestImage(300, 400)), width: 480},
		{name: "leaves an image exactly the target width alone", data: encodePNG(t, createTestImage(480, 100)), width: 480},
		{name: "reads webp and keeps it when a png thumbnail would be bigger", data: webp, width: 480},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, resized, err := imageprocessing.Thumbnail(tt.data, tt.width)
			require.NoError(t, err)
			assert.Equal(t, tt.wantResized, resized)
			if !tt.wantResized {
				assert.Nil(t, got)
				return
			}
			decoded, err := png.Decode(bytes.NewReader(got))
			require.NoError(t, err)
			assert.Equal(t, tt.wantSize, decoded.Bounds().Size())
		})
	}

	t.Run("keeps transparency", func(t *testing.T) {
		t.Parallel()

		src := image.NewNRGBA(image.Rect(0, 0, 960, 960))
		got, _, err := imageprocessing.Thumbnail(encodePNG(t, src), 480)
		require.NoError(t, err)
		decoded, err := png.Decode(bytes.NewReader(got))
		require.NoError(t, err)
		_, _, _, a := decoded.At(10, 10).RGBA()
		assert.Zero(t, a)
	})

	t.Run("keeps the original when the thumbnail would be bigger", func(t *testing.T) {
		t.Parallel()

		flat := encodePNG(t, blockImage(1600, 2000))
		got, resized, err := imageprocessing.Thumbnail(flat, 480)
		require.NoError(t, err)
		assert.False(t, resized)
		assert.Nil(t, got)
	})

	t.Run("rejects data that is not an image", func(t *testing.T) {
		t.Parallel()

		_, _, err := imageprocessing.Thumbnail([]byte("nope"), 480)
		assert.ErrorContains(t, err, "failed to decode image")
	})
}

func blockImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(((x/8)*37 + (y/8)*91) % 256)
			img.Set(x, y, color.RGBA{v, v ^ 0x55, uint8(x / 8), 255})
		}
	}
	return img
}

func TestUnitThumbnailKey(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "items/u/abc.png.w480.png", imageprocessing.ThumbnailKey("items/u/abc.png", 480))
}
