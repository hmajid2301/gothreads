package imageprocessing_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/imageprocessing"
)

func TestProcessImage(t *testing.T) {
	t.Parallel()

	t.Run("processes valid png", func(t *testing.T) {
		t.Parallel()

		img := createTestImage(10, 10)
		pngBytes := encodePNG(t, img)

		result, err := imageprocessing.ProcessImage(pngBytes)
		require.NoError(t, err)
		assert.NotEmpty(t, result)
	})

	t.Run("processes valid jpeg", func(t *testing.T) {
		t.Parallel()

		img := createTestImage(10, 10)
		jpegBytes := encodeJPEG(t, img)

		result, err := imageprocessing.ProcessImage(jpegBytes)
		require.NoError(t, err)
		assert.NotEmpty(t, result)
	})

	t.Run("rejects invalid data", func(t *testing.T) {
		t.Parallel()

		_, err := imageprocessing.ProcessImage([]byte("not an image"))
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to decode image")
	})

	t.Run("rejects empty data", func(t *testing.T) {
		t.Parallel()

		_, err := imageprocessing.ProcessImage([]byte{})
		assert.Error(t, err)
	})
}

func createTestImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 25), uint8(y * 25), 128, 255})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}
