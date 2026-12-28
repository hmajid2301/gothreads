package imageprocessing

import (
	"bytes"
	"fmt"
	"image"
	"math"
)

const (
	opaqueAlpha = 32
	maxSamples  = 1 << 18
)

// ok is false when the image has no transparent pixels (it kept its background) or no opaque ones.
func MeasureLuminance(data []byte) (luminance float64, ok bool, err error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, false, fmt.Errorf("failed to decode image for luminance: %w", err)
	}
	b := img.Bounds()
	step := max(1, int(math.Ceil(math.Sqrt(float64(b.Dx()*b.Dy())/maxSamples))))
	var sum float64
	var opaque, transparent int
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, a := img.At(x, y).RGBA()
			if a>>8 <= opaqueAlpha {
				transparent++
				continue
			}
			opaque++
			sum += relativeLuminance(unpremultiply(r, a), unpremultiply(g, a), unpremultiply(bl, a))
		}
	}
	if opaque == 0 || transparent == 0 {
		return 0, false, nil
	}
	return sum / float64(opaque), true, nil
}

func unpremultiply(c, a uint32) float64 {
	return float64(c) / float64(a)
}

func relativeLuminance(r, g, b float64) float64 {
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

func linear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}
