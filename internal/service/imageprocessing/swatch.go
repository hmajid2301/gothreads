package imageprocessing

import (
	"bytes"
	"fmt"
	"image"
	"math"
)

func MeasureSwatch(data []byte) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("failed to decode image for colour: %w", err)
	}
	b := img.Bounds()
	const colourSamples = 128 * 128
	step := max(1, int(math.Ceil(math.Sqrt(float64(b.Dx()*b.Dy())/colourSamples))))
	votes := make(map[string]int)
	var total, opaque, transparent int
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, a := img.At(x, y).RGBA()
			total++
			switch {
			case a>>8 <= opaqueAlpha:
				transparent++
			case a>>8 >= 230:
				opaque++
				votes[pixelSwatch(rgb{unpremultiply(r, a), unpremultiply(g, a), unpremultiply(bl, a)})]++
			}
		}
	}
	if opaque < 16 || opaque*20 < total || transparent*20 < total {
		return "", nil
	}
	for swatch, n := range votes {
		if n*5 >= opaque*3 {
			return swatch, nil
		}
	}
	return "", nil
}

type rgb struct{ r, g, b float64 }

func pixelSwatch(c rgb) string {
	hi, lo := max(c.r, c.g, c.b), min(c.r, c.g, c.b)
	light, chroma := (hi+lo)/2, hi-lo
	switch {
	case light < 0.13:
		return "Black"
	case light >= 0.87 && chroma < 0.10:
		return "White"
	case chroma < min(0.08, light*0.22):
		return "Grey"
	}
	var hue float64
	switch hi {
	case c.r:
		hue = (c.g - c.b) / chroma
	case c.g:
		hue = (c.b-c.r)/chroma + 2
	default:
		hue = (c.r-c.g)/chroma + 4
	}
	hue = math.Mod(hue*60+360, 360)
	switch {
	case hue < 16 || hue >= 342:
		switch {
		case light < 0.35:
			return "Burgundy"
		case light > 0.65:
			return "Pink"
		default:
			return "Red"
		}
	case hue < 68:
		switch {
		case light >= 0.58 && chroma < 0.32:
			return "Beige"
		case hue >= 45 && light >= 0.39 && chroma >= 0.35:
			return "Yellow"
		case light < 0.40 || chroma < 0.40:
			return "Brown"
		default:
			return "Orange"
		}
	case hue < 178:
		return "Green"
	case hue < 253:
		switch {
		case light < 0.32:
			return "Navy"
		case light >= 0.63:
			return "Light blue"
		default:
			return "Blue"
		}
	case hue < 315:
		return "Purple"
	case light < 0.31:
		return "Burgundy"
	default:
		return "Pink"
	}
}
