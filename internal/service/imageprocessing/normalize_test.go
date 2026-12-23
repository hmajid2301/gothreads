package imageprocessing_test

import (
	"bytes"
	"image"
	"image/color"
	"net/http"
	"testing"

	"github.com/gen2brain/gav1d/avif"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/imageprocessing"
)

func TestUnitNormalizeUpload(t *testing.T) {
	t.Parallel()

	opaque := createTestImage(16, 8)
	jpegData := encodeJPEG(t, opaque)

	tests := []struct {
		name     string
		data     []byte
		wantType string
		wantSame bool
		wantErr  bool
	}{
		{name: "jpeg passes through", data: jpegData, wantType: "image/jpeg", wantSame: true},
		{name: "png passes through", data: encodePNG(t, opaque), wantType: "image/png", wantSame: true},
		{name: "opaque avif becomes jpeg", data: encodeAVIF(t, opaque), wantType: "image/jpeg"},
		{name: "transparent avif becomes png", data: encodeAVIF(t, transparentImage(16, 8)), wantType: "image/png"},
		{name: "broken avif is an error", data: brokenAVIF(), wantErr: true},
		{name: "non-image passes through", data: []byte("not an image"), wantType: "text/plain; charset=utf-8", wantSame: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := imageprocessing.NormalizeUpload(tt.data)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantType, http.DetectContentType(got))
			if tt.wantSame {
				assert.Equal(t, tt.data, got)
				return
			}
			cfg, _, err := image.DecodeConfig(bytes.NewReader(got))
			require.NoError(t, err)
			assert.Equal(t, 16, cfg.Width)
			assert.Equal(t, 8, cfg.Height)
		})
	}
}

func encodeAVIF(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, avif.Encode(&buf, img))
	return buf.Bytes()
}

func transparentImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: 200, G: 50, B: 50, A: uint8(x * 16)})
		}
	}
	return img
}

func brokenAVIF() []byte {
	return append([]byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00mif1avifmiaf"), bytes.Repeat([]byte{0xff}, 64)...)
}
