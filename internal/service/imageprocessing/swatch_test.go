package imageprocessing_test

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/imageprocessing"
)

func TestUnitMeasureSwatch(t *testing.T) {
	navy := color.NRGBA{R: 31, G: 42, B: 68, A: 255}
	blue := color.NRGBA{R: 148, G: 198, B: 230, A: 255}
	white := color.NRGBA{R: 247, G: 246, B: 242, A: 255}
	black := color.NRGBA{R: 25, G: 23, B: 22, A: 255}
	red := color.NRGBA{R: 190, G: 38, B: 45, A: 255}
	tests := []struct {
		name string
		base color.NRGBA
		edit func(*image.NRGBA)
		want string
	}{
		{name: "navy", base: navy, want: "Navy"},
		{name: "beige", base: color.NRGBA{R: 212, G: 190, B: 157, A: 255}, want: "Beige"},
		{name: "black", base: black, want: "Black"},
		{name: "white", base: white, want: "White"},
		{name: "light blue", base: blue, want: "Light blue"},
		{name: "grey", base: color.NRGBA{R: 131, G: 134, B: 139, A: 255}, want: "Grey"},
		{name: "orange", base: color.NRGBA{R: 255, G: 128, A: 255}, want: "Orange"},
		{name: "brown", base: color.NRGBA{R: 139, G: 94, B: 60, A: 255}, want: "Brown"},
		{name: "two equally prominent colours", base: navy, edit: func(img *image.NRGBA) {
			draw.Draw(img, image.Rect(20, 4, 36, 36), image.NewUniform(white), image.Point{}, draw.Src)
		}},
		{name: "specks, shadow and translucent fringe", base: blue, want: "Light blue", edit: func(img *image.NRGBA) {
			draw.Draw(img, image.Rect(4, 32, 36, 36), image.NewUniform(black), image.Point{}, draw.Src)
			draw.Draw(img, image.Rect(0, 0, 40, 4), image.NewUniform(color.NRGBA{R: 255, A: 128}), image.Point{}, draw.Src)
			img.SetNRGBA(12, 12, red)
		}},
		{name: "blue denim with a shaded section", base: color.NRGBA{R: 75, G: 124, B: 155, A: 255}, want: "Blue", edit: func(img *image.NRGBA) {
			draw.Draw(img, image.Rect(4, 25, 36, 36), image.NewUniform(navy), image.Point{}, draw.Src)
		}},
		{name: "dark indigo is not grey", base: color.NRGBA{R: 33, G: 43, B: 52, A: 255}, want: "Navy"},
		{name: "mostly transparent with only specks", edit: func(img *image.NRGBA) { img.SetNRGBA(19, 20, navy) }},
		{name: "opaque photograph", base: navy, edit: func(img *image.NRGBA) {
			draw.Draw(img, img.Bounds(), image.NewUniform(navy), image.Point{}, draw.Src)
			img.SetNRGBA(0, 0, color.NRGBA{})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
			draw.Draw(img, image.Rect(4, 4, 36, 36), image.NewUniform(tt.base), image.Point{}, draw.Src)
			if tt.edit != nil {
				tt.edit(img)
			}
			var data bytes.Buffer
			require.NoError(t, png.Encode(&data, img))

			got, err := imageprocessing.MeasureSwatch(data.Bytes())

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
