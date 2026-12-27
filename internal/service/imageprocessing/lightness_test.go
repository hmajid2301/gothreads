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

func TestUnitMeasureLuminance(t *testing.T) {
	t.Parallel()

	white := color.NRGBA{R: 0xF7, G: 0xF7, B: 0xF5, A: 0xFF}
	navy := color.NRGBA{R: 0x1F, G: 0x2A, B: 0x44, A: 0xFF}

	tests := []struct {
		name   string
		image  []byte
		wantLo float64
		wantHi float64
		wantOK bool
	}{
		{name: "white sock", image: cutout(t, garment{colour: white}), wantLo: 0.9, wantHi: 0.95, wantOK: true},
		{name: "white sock with navy stripes", image: cutout(t, garment{colour: white, stripe: &navy, every: 5}), wantLo: 0.7, wantHi: 0.8, wantOK: true},
		{name: "cream tee", image: cutout(t, garment{colour: color.NRGBA{R: 0xF1, G: 0xE6, B: 0xD0, A: 0xFF}}), wantLo: 0.78, wantHi: 0.82, wantOK: true},
		{name: "light grey marl", image: cutout(t, garment{colour: color.NRGBA{R: 0xC4, G: 0xC4, B: 0xC2, A: 0xFF}, marl: 24}), wantLo: 0.45, wantHi: 0.55, wantOK: true},
		{name: "navy jumper", image: cutout(t, garment{colour: navy}), wantLo: 0, wantHi: 0.05, wantOK: true},
		{name: "black jeans", image: cutout(t, garment{colour: color.NRGBA{R: 0x12, G: 0x12, B: 0x14, A: 0xFF}}), wantLo: 0, wantHi: 0.01, wantOK: true},
		{name: "mid grey trousers", image: cutout(t, garment{colour: color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xFF}, marl: 16}), wantLo: 0.17, wantHi: 0.22, wantOK: true},
		{name: "faint halo is ignored", image: cutout(t, garment{colour: navy, halo: &color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x18}}), wantLo: 0, wantHi: 0.05, wantOK: true},
		{name: "photo that kept its background is unknown", image: opaquePhoto(t, white)},
		{name: "fully transparent image is unknown", image: cutout(t, garment{colour: color.NRGBA{}})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			luminance, ok, err := imageprocessing.MeasureLuminance(tt.image)

			require.NoError(t, err)
			assert.Equal(t, tt.wantOK, ok)
			assert.GreaterOrEqual(t, luminance, tt.wantLo)
			assert.LessOrEqual(t, luminance, tt.wantHi)
		})
	}
}

func TestUnitMeasureLuminanceRejectsGarbage(t *testing.T) {
	t.Parallel()

	_, ok, err := imageprocessing.MeasureLuminance([]byte("not an image"))

	require.Error(t, err)
	assert.False(t, ok)
}

type garment struct {
	colour color.NRGBA
	stripe *color.NRGBA
	every  int
	marl   uint8
	halo   *color.NRGBA
}

// cutout draws a garment in the middle of a transparent 48x48 canvas, like a background-removed photo.
func cutout(t *testing.T, g garment) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 48, 48))
	for y := range 48 {
		for x := range 48 {
			switch {
			case x >= 10 && x < 38 && y >= 6 && y < 42:
				c := g.colour
				if g.stripe != nil && y%g.every == 0 {
					c = *g.stripe
				}
				if g.marl > 0 && (x*7+y*13)%3 == 0 {
					c.R, c.G, c.B = c.R-g.marl, c.G-g.marl, c.B-g.marl
				}
				img.SetNRGBA(x, y, c)
			case g.halo != nil && x >= 6 && x < 42 && y >= 2 && y < 46:
				img.SetNRGBA(x, y, *g.halo)
			}
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func opaquePhoto(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}
