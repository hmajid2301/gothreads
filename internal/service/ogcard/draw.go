package ogcard

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

const ellipsis = "…"

type roundRect struct {
	rect   image.Rectangle
	radius float64
}

func (m roundRect) ColorModel() color.Model { return color.AlphaModel }

func (m roundRect) Bounds() image.Rectangle { return m.rect }

func (m roundRect) At(x, y int) color.Color {
	if !(image.Point{X: x, Y: y}).In(m.rect) {
		return color.Alpha{}
	}
	px, py := float64(x)+0.5, float64(y)+0.5
	dx := max(float64(m.rect.Min.X)+m.radius-px, 0, px-(float64(m.rect.Max.X)-m.radius))
	dy := max(float64(m.rect.Min.Y)+m.radius-py, 0, py-(float64(m.rect.Max.Y)-m.radius))
	if dx == 0 || dy == 0 {
		return color.Alpha{A: 0xFF}
	}
	coverage := min(max(m.radius-math.Hypot(dx, dy)+0.5, 0), 1)
	return color.Alpha{A: uint8(coverage * 0xFF)}
}

func fillRound(dst draw.Image, r image.Rectangle, radius int, c color.Color) {
	draw.DrawMask(dst, r, image.NewUniform(c), image.Point{}, roundRect{rect: r, radius: float64(radius)}, r.Min, draw.Over)
}

func drawRoundImage(dst draw.Image, r image.Rectangle, radius int, src image.Image) {
	draw.DrawMask(dst, r, src, src.Bounds().Min, roundRect{rect: r, radius: float64(radius)}, r.Min, draw.Over)
}

type panelInput struct {
	Rect   image.Rectangle
	Radius int
	Border int
	Shadow int
	Fill   color.Color
}

func panel(dst draw.Image, in panelInput) image.Rectangle {
	if in.Shadow > 0 {
		fillRound(dst, in.Rect.Add(image.Pt(in.Shadow, in.Shadow)), in.Radius, Ink)
	}
	fillRound(dst, in.Rect, in.Radius, Ink)
	inner := in.Rect.Inset(in.Border)
	fillRound(dst, inner, max(in.Radius-in.Border, 0), in.Fill)
	return inner
}

type textInput struct {
	Face     font.Face
	Text     string
	X, Y     int
	Colour   color.Color
	Tracking int
}

func drawText(dst draw.Image, in textInput) {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(in.Colour), Face: in.Face, Dot: fixed.P(in.X, in.Y)}
	if in.Tracking == 0 {
		d.DrawString(in.Text)
		return
	}
	for _, r := range in.Text {
		d.DrawString(string(r))
		d.Dot.X += fixed.I(in.Tracking)
	}
}

func textWidth(face font.Face, s string, tracking int) int {
	w := font.MeasureString(face, s).Ceil()
	if tracking > 0 {
		w += tracking * max(utf8.RuneCountInString(s)-1, 0)
	}
	return w
}

func truncate(face font.Face, s string, maxWidth int) string {
	if textWidth(face, s, 0) <= maxWidth {
		return s
	}
	runes := []rune(s)
	for n := len(runes) - 1; n > 0; n-- {
		cut := strings.TrimRight(string(runes[:n]), " ")
		if textWidth(face, cut+ellipsis, 0) <= maxWidth {
			return cut + ellipsis
		}
	}
	return ellipsis
}

func wrap(face font.Face, s string, maxWidth, maxLines int) (lines []string, fits bool) {
	words := strings.Fields(s)
	var line string
	for i, word := range words {
		candidate := word
		if line != "" {
			candidate = line + " " + word
		}
		if textWidth(face, candidate, 0) <= maxWidth || line == "" {
			line = candidate
			continue
		}
		lines = append(lines, line)
		if len(lines) == maxLines {
			rest := strings.Join(append([]string{lines[maxLines-1]}, words[i:]...), " ")
			lines[maxLines-1] = truncate(face, rest, maxWidth)
			return lines, false
		}
		line = word
	}
	if line != "" {
		lines = append(lines, line)
	}
	for i, l := range lines {
		if textWidth(face, l, 0) > maxWidth {
			lines[i] = truncate(face, l, maxWidth)
			fits = false
			return lines, fits
		}
	}
	return lines, true
}

// glyphFace draws runes Fredoka lacks with the Go fonts; kerning only applies within the primary font.
type glyphFace struct {
	font.Face
	fallback font.Face
	covers   func(rune) bool
}

func (g glyphFace) pick(r rune) font.Face {
	if g.covers(r) {
		return g.Face
	}
	return g.fallback
}

func (g glyphFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return g.pick(r).Glyph(dot, r)
}

func (g glyphFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return g.pick(r).GlyphBounds(r)
}

func (g glyphFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return g.pick(r).GlyphAdvance(r)
}

func (g glyphFace) Kern(r0, r1 rune) fixed.Int26_6 {
	if g.covers(r0) && g.covers(r1) {
		return g.Face.Kern(r0, r1)
	}
	return 0
}

func (g glyphFace) Close() error {
	return errors.Join(g.Face.Close(), g.fallback.Close())
}
