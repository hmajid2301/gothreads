package imageprocessing_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service/imageprocessing"
)

func TestUnitDetectMedia(t *testing.T) {
	t.Parallel()

	img := createTestImage(4, 4)

	tests := []struct {
		name          string
		data          []byte
		wantType      string
		wantExtension string
	}{
		{name: "png", data: encodePNG(t, img), wantType: "image/png", wantExtension: ".png"},
		{name: "jpeg", data: encodeJPEG(t, img), wantType: "image/jpeg", wantExtension: ".jpg"},
		{name: "webp", data: []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), wantType: "image/webp", wantExtension: ".webp"},
		{name: "unknown", data: []byte("not an image"), wantType: "text/plain; charset=utf-8", wantExtension: ".bin"},
		{name: "empty", data: []byte{}, wantType: "text/plain; charset=utf-8", wantExtension: ".bin"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := imageprocessing.DetectMedia(tt.data)
			assert.Equal(t, tt.wantType, got.ContentType)
			assert.Equal(t, tt.wantExtension, got.Extension)
		})
	}
}
