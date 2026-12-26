package ogcard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
)

const (
	Width  = 1200
	Height = 630

	// Bump when the drawing changes so cached PNGs are re-rendered.
	renderVersion = 1
)

// Sherbet palette, mirrored from the @theme block in static/css/input.css.
var (
	Ink        = color.RGBA{R: 0x3A, G: 0x1F, B: 0x3D, A: 0xFF}
	Paper      = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	Surface    = color.RGBA{R: 0xFF, G: 0xE9, B: 0xDA, A: 0xFF}
	Muted      = color.RGBA{R: 0x7A, G: 0x64, B: 0x75, A: 0xFF}
	BorderSoft = color.RGBA{R: 0xE6, G: 0xD3, B: 0xD9, A: 0xFF}
	Primary    = color.RGBA{R: 0xFF, G: 0x9A, B: 0x4D, A: 0xFF}
	Secondary  = color.RGBA{R: 0xB4, G: 0xEB, B: 0xC4, A: 0xFF}
	Accent     = color.RGBA{R: 0xFF, G: 0xA3, B: 0xCF, A: 0xFF}
	Info       = color.RGBA{R: 0xA9, G: 0xC1, B: 0xFF, A: 0xFF}
	Highlight  = color.RGBA{R: 0xFF, G: 0xE3, B: 0x80, A: 0xFF}
	Lilac      = color.RGBA{R: 0xD9, G: 0xC2, B: 0xFF, A: 0xFF}
)

type Stat struct {
	Label string
	Value string
}

type Piece struct {
	Name     string
	Brand    string
	ImageKey string
	Fill     color.RGBA
}

type Card struct {
	Name    string
	Code    string
	Type    string
	Owner   string
	Frame   color.RGBA
	HeroKey string
	Pieces  []Piece
	More    int
	Stats   []Stat
}

type Art struct {
	Hero   image.Image
	Pieces []image.Image
}

func (c Card) Version() string {
	data, _ := json.Marshal(struct {
		Card
		Render int
	}{c, renderVersion})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
