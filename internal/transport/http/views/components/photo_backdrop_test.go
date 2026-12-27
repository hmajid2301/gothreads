package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitPhotoBackdrop(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		in          components.PhotoBackdropInput
		wantTone    components.PhotoTone
		wantBack    string
		wantOutline string
	}{
		{name: "unknown photo keeps the dark-mode backdrop", in: components.PhotoBackdropInput{}, wantBack: "dark:bg-photo"},
		{name: "navy cut-out keeps the backdrop with an outline", in: components.PhotoBackdropInput{Luminance: new(float32(0.03))}, wantTone: components.PhotoToneDark, wantBack: "dark:bg-photo", wantOutline: "photo-cutout"},
		{name: "dark-mode cut-off is exclusive", in: components.PhotoBackdropInput{Luminance: new(float32(components.DarkModeDeepLuminance))}, wantTone: components.PhotoToneDark, wantBack: "dark:bg-photo", wantOutline: "photo-cutout"},
		{name: "light grey marl goes deep in dark mode only", in: components.PhotoBackdropInput{Luminance: new(float32(0.5))}, wantTone: components.PhotoToneDim, wantBack: "dark:bg-photo-deep", wantOutline: "photo-cutout"},
		{name: "light-mode cut-off is exclusive", in: components.PhotoBackdropInput{Luminance: new(float32(components.LightModeDeepLuminance))}, wantTone: components.PhotoToneDim, wantBack: "dark:bg-photo-deep", wantOutline: "photo-cutout"},
		{name: "white sock goes deep in both modes", in: components.PhotoBackdropInput{Luminance: new(float32(0.93))}, wantTone: components.PhotoToneLight, wantBack: "bg-photo-deep", wantOutline: "photo-cutout"},
		{name: "solid frame for an unknown photo", in: components.PhotoBackdropInput{Frame: components.PhotoFrameSolid}, wantBack: "bg-photo"},
		{name: "solid frame for a mid-light cut-out", in: components.PhotoBackdropInput{Luminance: new(float32(0.5)), Frame: components.PhotoFrameSolid}, wantTone: components.PhotoToneDim, wantBack: "bg-photo dark:bg-photo-deep", wantOutline: "photo-cutout"},
		{name: "solid frame for a white cut-out", in: components.PhotoBackdropInput{Luminance: new(float32(0.93)), Frame: components.PhotoFrameSolid}, wantTone: components.PhotoToneLight, wantBack: "bg-photo-deep", wantOutline: "photo-cutout"},
		{name: "surface frame for an unknown photo", in: components.PhotoBackdropInput{Frame: components.PhotoFrameSurface}, wantBack: "bg-surface dark:bg-photo"},
		{name: "surface frame for a mid-light cut-out", in: components.PhotoBackdropInput{Luminance: new(float32(0.5)), Frame: components.PhotoFrameSurface}, wantTone: components.PhotoToneDim, wantBack: "bg-surface dark:bg-photo-deep", wantOutline: "photo-cutout"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantTone, components.Tone(tt.in.Luminance))
			assert.Equal(t, tt.wantBack, components.PhotoBackdrop(tt.in))
			assert.Equal(t, tt.wantOutline, components.PhotoCutout(tt.in.Luminance))
		})
	}
}
