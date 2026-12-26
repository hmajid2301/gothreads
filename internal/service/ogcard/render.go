package ogcard

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"strings"

	"github.com/disintegration/imaging"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/text/unicode/norm"
)

const (
	margin     = 48
	gap        = 40
	artWidth   = 564
	border     = 6
	shadow     = 8
	radius     = 24
	footerBase = Height - margin + 6
	maxRows    = 4
	maxRowH    = 58
	minRowH    = 50
	untitled   = "Untitled outfit"
)

type nameFit struct {
	size  float64
	lines int
}

// One big line reads best; wrap to two lines only once the name no longer fits at 38px.
// Sizes stop at 48px so a short name leaves room for four pieces in the info panel.
var nameFits = []nameFit{{48, 1}, {42, 1}, {38, 1}, {42, 2}, {38, 2}, {34, 2}}

type Renderer struct {
	medium       *sfnt.Font
	bold         *sfnt.Font
	fallbackMed  *sfnt.Font
	fallbackBold *sfnt.Font
}

type NewRendererInput struct {
	Medium []byte
	Bold   []byte
}

func NewRenderer(in NewRendererInput) (*Renderer, error) {
	medium, err := opentype.Parse(in.Medium)
	if err != nil {
		return nil, fmt.Errorf("failed to parse medium font: %w", err)
	}
	bold, err := opentype.Parse(in.Bold)
	if err != nil {
		return nil, fmt.Errorf("failed to parse bold font: %w", err)
	}
	fallbackMed, err := opentype.Parse(gomedium.TTF)
	if err != nil {
		return nil, fmt.Errorf("failed to parse fallback medium font: %w", err)
	}
	fallbackBold, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, fmt.Errorf("failed to parse fallback bold font: %w", err)
	}
	return &Renderer{medium: medium, bold: bold, fallbackMed: fallbackMed, fallbackBold: fallbackBold}, nil
}

// faces are created per render because opentype faces and sfnt buffers are not safe for concurrent use.
type faces struct {
	r     *Renderer
	cache map[string]font.Face
	buf   sfnt.Buffer
}

func (f *faces) has(src *sfnt.Font, r rune) bool {
	idx, err := src.GlyphIndex(&f.buf, r)
	return err == nil && idx != 0
}

func (f *faces) drawable(r rune) bool {
	return (f.has(f.r.bold, r) || f.has(f.r.fallbackBold, r)) && (f.has(f.r.medium, r) || f.has(f.r.fallbackMed, r))
}

// clean drops runes neither font can draw (emoji, CJK, …) so they don't render as boxes.
func (f *faces) clean(s string) string {
	words := strings.Fields(norm.NFC.String(s))
	kept := words[:0]
	for _, word := range words {
		word = strings.Map(func(r rune) rune {
			if f.drawable(r) {
				return r
			}
			return -1
		}, word)
		if word != "" {
			kept = append(kept, word)
		}
	}
	return strings.Join(kept, " ")
}

func (f *faces) cleanCard(card Card) Card {
	card.Name = f.clean(card.Name)
	if card.Name == "" {
		card.Name = untitled
	}
	card.Code, card.Type, card.Owner = f.clean(card.Code), f.clean(card.Type), f.clean(card.Owner)
	pieces := make([]Piece, len(card.Pieces))
	for i, piece := range card.Pieces {
		piece.Name, piece.Brand = f.clean(piece.Name), f.clean(piece.Brand)
		pieces[i] = piece
	}
	card.Pieces = pieces
	stats := make([]Stat, len(card.Stats))
	for i, stat := range card.Stats {
		stats[i] = Stat{Label: f.clean(stat.Label), Value: f.clean(stat.Value)}
	}
	card.Stats = stats
	return card
}

func (f *faces) get(bold bool, size float64) font.Face {
	key := fmt.Sprintf("%t/%v", bold, size)
	if face, ok := f.cache[key]; ok {
		return face
	}
	src, fallback := f.r.medium, f.r.fallbackMed
	if bold {
		src, fallback = f.r.bold, f.r.fallbackBold
	}
	opts := &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone}
	primary, err := opentype.NewFace(src, opts)
	if err != nil {
		f.cache[key] = basicfont.Face7x13
		return basicfont.Face7x13
	}
	var face = primary
	if back, err := opentype.NewFace(fallback, opts); err == nil {
		face = glyphFace{Face: primary, fallback: back, covers: func(r rune) bool { return f.has(src, r) }}
	}
	f.cache[key] = face
	return face
}

func (f *faces) close() {
	for _, face := range f.cache {
		_ = face.Close()
	}
}

func (r *Renderer) Render(card Card, art Art) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(card.Frame), image.Point{}, draw.Src)
	f := &faces{r: r, cache: map[string]font.Face{}}
	defer f.close()
	card = f.cleanCard(card)

	artRect := image.Rect(margin, margin, margin+artWidth, Height-margin)
	inner := panel(dst, panelInput{Rect: artRect, Radius: radius, Border: border, Shadow: shadow, Fill: Paper})
	drawArt(dst, f, artInput{Area: inner.Inset(10), Card: card, Art: art})

	x0, x1 := artRect.Max.X+gap, Width-margin-shadow
	y := drawNamePlate(dst, f, image.Rectangle{Min: image.Pt(x0, margin), Max: image.Pt(x1, margin)}, card.Name)

	code := f.get(true, 22)
	if card.Code != "" {
		y += 34
		drawText(dst, textInput{Face: code, Text: card.Code, X: x1 - textWidth(code, card.Code, 3), Y: y, Colour: Ink, Tracking: 3})
	}

	drawInfo(dst, f, image.Rect(x0, y+14, x1, footerBase-50), card)

	footer := f.get(true, 26)
	drawText(dst, textInput{Face: footer, Text: truncate(footer, card.Owner, 300), X: x0, Y: footerBase, Colour: Ink})
	drawText(dst, textInput{Face: footer, Text: "go threads", X: x1 - textWidth(footer, "go threads", 0), Y: footerBase, Colour: Ink})
	return dst
}

func Encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("failed to encode og card: %w", err)
	}
	return buf.Bytes(), nil
}

func drawNamePlate(dst draw.Image, f *faces, area image.Rectangle, name string) int {
	const padX, padY = 22, 16
	name = strings.ToUpper(strings.TrimSpace(name))
	width := area.Dx() - 2*(padX+border)

	var face font.Face
	var lines []string
	var size float64
	for _, fit := range nameFits {
		size = fit.size
		face = f.get(true, size)
		var fits bool
		if lines, fits = wrap(face, name, width, fit.lines); fits {
			break
		}
	}
	lineHeight := int(size * 1.08)
	height := 2*(padY+border) + lineHeight*len(lines)
	plate := image.Rect(area.Min.X, area.Min.Y, area.Max.X, area.Min.Y+height)
	inner := panel(dst, panelInput{Rect: plate, Radius: 18, Border: border - 1, Shadow: 5, Fill: Paper})

	ascent := face.Metrics().Ascent.Ceil()
	descent := face.Metrics().Descent.Ceil()
	baseline := inner.Min.Y + padY + (lineHeight+ascent-descent)/2
	for _, line := range lines {
		drawText(dst, textInput{Face: face, Text: line, X: inner.Min.X + padX, Y: baseline, Colour: Ink})
		baseline += lineHeight
	}
	return plate.Max.Y
}

func drawInfo(dst draw.Image, f *faces, area image.Rectangle, card Card) {
	const padX = 20
	inner := panel(dst, panelInput{Rect: area, Radius: 16, Border: border - 1, Shadow: 5, Fill: Paper})
	x, width := inner.Min.X+padX, inner.Dx()-2*padX

	typeFace := f.get(true, 24)
	y := inner.Min.Y + 36
	drawText(dst, textInput{Face: typeFace, Text: truncate(typeFace, card.Type, width), X: x, Y: y, Colour: Ink})

	statsTop := inner.Max.Y - 50
	nameFace, brandFace, moreFace := f.get(true, 24), f.get(false, 19), f.get(false, 19)
	rowTop := y + 14
	rows, rowHeight := pieceRows(rowsInput{Space: statsTop - rowTop, Pieces: len(card.Pieces), More: card.More})
	for i, piece := range card.Pieces[:rows] {
		if i > 0 {
			draw.Draw(dst, image.Rect(x, rowTop, x+width, rowTop+2), image.NewUniform(BorderSoft), image.Point{}, draw.Src)
		}
		nameY := rowTop + rowHeight - 28
		if piece.Brand == "" {
			nameY = rowTop + rowHeight - 20
		}
		drawText(dst, textInput{Face: nameFace, Text: truncate(nameFace, piece.Name, width), X: x, Y: nameY, Colour: Ink})
		if piece.Brand != "" {
			drawText(dst, textInput{Face: brandFace, Text: truncate(brandFace, piece.Brand, width), X: x, Y: rowTop + rowHeight - 6, Colour: Muted})
		}
		rowTop += rowHeight
	}
	if more := card.More + len(card.Pieces) - rows; more > 0 {
		drawText(dst, textInput{Face: moreFace, Text: fmt.Sprintf("+%d more", more), X: x, Y: rowTop + 26, Colour: Muted})
	}

	draw.Draw(dst, image.Rect(x, statsTop, x+width, statsTop+3), image.NewUniform(Ink), image.Point{}, draw.Src)
	statFace := f.get(true, 21)
	sx := x
	for _, stat := range card.Stats {
		text := fmt.Sprintf("%s %s", strings.ToUpper(stat.Label), stat.Value)
		drawText(dst, textInput{Face: statFace, Text: text, X: sx, Y: statsTop + 34, Colour: Ink, Tracking: 1})
		sx += textWidth(statFace, text, 1) + 28
	}
}

type rowsInput struct {
	Space  int
	Pieces int
	More   int
}

// pieceRows shrinks rows towards minRowH before it hides a piece behind "+N more".
func pieceRows(in rowsInput) (rows, height int) {
	const moreLine = 32
	for rows = min(in.Pieces, maxRows); rows > 0; rows-- {
		space := in.Space
		if rows < in.Pieces || in.More > 0 {
			space -= moreLine
		}
		if height = min(space/rows, maxRowH); height >= minRowH {
			return rows, height
		}
	}
	return 0, maxRowH
}

type artInput struct {
	Area image.Rectangle
	Card Card
	Art  Art
}

func drawArt(dst draw.Image, f *faces, in artInput) {
	const artRadius = 14
	if in.Art.Hero != nil {
		drawRoundImage(dst, in.Area, artRadius, imaging.Fill(in.Art.Hero, in.Area.Dx(), in.Area.Dy(), imaging.Center, imaging.Lanczos))
		return
	}
	if len(in.Card.Pieces) == 0 {
		drawTile(dst, f, tileInput{Cell: in.Area, Piece: Piece{Name: in.Card.Name, Fill: Surface}})
		return
	}
	for i, cell := range collageCells(in.Area, min(len(in.Card.Pieces), 4)) {
		tile := tileInput{Cell: cell, Piece: in.Card.Pieces[i]}
		if i < len(in.Art.Pieces) {
			tile.Image = in.Art.Pieces[i]
		}
		drawTile(dst, f, tile)
	}
}

type tileInput struct {
	Cell  image.Rectangle
	Piece Piece
	Image image.Image
}

func drawTile(dst draw.Image, f *faces, in tileInput) {
	const tileRadius = 14
	cell, img := in.Cell, in.Image
	if img == nil {
		fillRound(dst, cell, tileRadius, in.Piece.Fill)
		face := f.get(true, 96)
		initial := strings.ToUpper(string([]rune(strings.TrimSpace(in.Piece.Name) + "?")[0]))
		drawText(dst, textInput{
			Face: face, Text: initial, Colour: Ink,
			X: cell.Min.X + (cell.Dx()-textWidth(face, initial, 0))/2, Y: cell.Min.Y + cell.Dy()/2 + 34,
		})
		return
	}
	if opaque, ok := img.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		drawRoundImage(dst, cell, tileRadius, imaging.Fill(img, cell.Dx(), cell.Dy(), imaging.Center, imaging.Lanczos))
		return
	}
	fillRound(dst, cell, tileRadius, Surface)
	fit := imaging.Fit(img, cell.Dx()-36, cell.Dy()-36, imaging.Lanczos)
	offset := image.Pt(cell.Min.X+(cell.Dx()-fit.Bounds().Dx())/2, cell.Min.Y+(cell.Dy()-fit.Bounds().Dy())/2)
	draw.Draw(dst, fit.Bounds().Add(offset), fit, image.Point{}, draw.Over)
}

func collageCells(area image.Rectangle, n int) []image.Rectangle {
	const space = 10
	midX := area.Min.X + (area.Dx()-space)/2
	midY := area.Min.Y + (area.Dy()-space)/2
	left := image.Rect(area.Min.X, area.Min.Y, midX, area.Max.Y)
	right := image.Rect(midX+space, area.Min.Y, area.Max.X, area.Max.Y)
	switch n {
	case 1:
		return []image.Rectangle{area}
	case 2:
		return []image.Rectangle{left, right}
	case 3:
		return []image.Rectangle{
			image.Rect(left.Min.X, left.Min.Y, left.Max.X, midY),
			image.Rect(right.Min.X, right.Min.Y, right.Max.X, midY),
			image.Rect(area.Min.X, midY+space, area.Max.X, area.Max.Y),
		}
	default:
		return []image.Rectangle{
			image.Rect(left.Min.X, left.Min.Y, left.Max.X, midY),
			image.Rect(right.Min.X, right.Min.Y, right.Max.X, midY),
			image.Rect(left.Min.X, midY+space, left.Max.X, area.Max.Y),
			image.Rect(right.Min.X, midY+space, right.Max.X, area.Max.Y),
		}
	}
}
