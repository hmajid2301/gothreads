package imageprocessing

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitRatingImage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		input     []byte
		want      image.Point
		wantError string
	}{
		{name: "portrait", input: ratingTestPNG(t, image.Pt(100, 1600)), want: image.Pt(48, 768)},
		{name: "small photo", input: ratingTestPNG(t, image.Pt(50, 20)), want: image.Pt(50, 20)},
		{name: "malformed", input: []byte("not a photo"), wantError: "failed to decode rating photo"},
		{name: "oversized header", input: oversizedRatingTestPNG(t), wantError: "rating photo exceeds pixel limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			photo, err := RatingImage(tc.input)

			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "image/jpeg", photo.ContentType)
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(photo.Data))
			require.NoError(t, err)
			assert.Equal(t, tc.want, image.Pt(cfg.Width, cfg.Height))
		})
	}
}

func ratingTestPNG(t *testing.T, size image.Point) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rectangle{Max: size})))
	return b.Bytes()
}

func oversizedRatingTestPNG(t *testing.T) []byte {
	t.Helper()
	data := ratingTestPNG(t, image.Pt(1, 1))
	binary.BigEndian.PutUint32(data[16:20], 10000)
	binary.BigEndian.PutUint32(data[20:24], 10000)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	return data
}
