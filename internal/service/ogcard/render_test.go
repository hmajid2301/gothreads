package ogcard_test

import (
	"bytes"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/ogcard"
)

var update = flag.Bool("update", false, "rewrite golden images")

func TestUnitRender(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)

	tests := []struct {
		name   string
		golden string
		card   ogcard.Card
		art    ogcard.Art
	}{
		{
			name:   "hero photo with four pieces",
			golden: "hero.png",
			card:   testCard(),
			art:    ogcard.Art{Hero: photoLike(900, 1200)},
		},
		{
			name:   "collage when there is no photo",
			golden: "collage.png",
			card:   testCard(),
			art:    ogcard.Art{Pieces: []image.Image{cutOut(400, 500), nil, cutOut(500, 300), cutOut(300, 300)}},
		},
		{
			name:   "photo tiles fill their cells and a medium name stays on one line",
			golden: "photo-tiles.png",
			card: ogcard.Card{
				Name: "Saturday Market Run", Code: "OUT-D579C954", Type: "[Spell Card]", Frame: ogcard.Secondary, Owner: "by Haseeb",
				Pieces: []ogcard.Piece{{Name: "Rust Bomber Jacket", Brand: "Arket"}, {Name: "White Crew Tee", Brand: "Uniqlo"}, {Name: "Dark Straight Jeans"}},
				Stats:  []ogcard.Stat{{Label: "Pieces", Value: "3"}},
			},
			art: ogcard.Art{Pieces: []image.Image{photoLike(300, 400), photoLike(400, 300), photoLike(500, 200)}},
		},
		{
			name:   "long name wraps and no art",
			golden: "long-name.png",
			card: ogcard.Card{
				Name:  "Friday at the office then straight to dinner by the river",
				Code:  "OUT-00C0FFEE",
				Type:  "[Ritual Monster]",
				Frame: ogcard.Info,
				Owner: "by Haseeb",
				Stats: []ogcard.Stat{{Label: "Pieces", Value: "0"}, {Label: "Colours", Value: "—"}, {Label: "Brands", Value: "—"}},
			},
		},
		{
			name:   "short name keeps all four pieces",
			golden: "short-name.png",
			card: ogcard.Card{
				Name: "Gig Night", Code: "OUT-086CD641", Type: "[Trap Card]", Frame: ogcard.Accent, Owner: "by Haseeb",
				Pieces: []ogcard.Piece{
					{Name: "Black Leather Jacket", Brand: "AllSaints"},
					{Name: "Grey Everyday Tee", Brand: "COS"},
					{Name: "Levi's 501 Stack", Brand: "Levi's"},
					{Name: "White Court Trainers", Brand: "Puma"},
				},
				Stats: []ogcard.Stat{{Label: "Pieces", Value: "4"}, {Label: "Colours", Value: "4"}, {Label: "Brands", Value: "4"}},
			},
			art: ogcard.Art{Pieces: []image.Image{photoLike(300, 400), photoLike(400, 300), photoLike(500, 200), photoLike(300, 300)}},
		},
		{
			name:   "short name with more pieces than rows",
			golden: "short-name-more.png",
			card: func() ogcard.Card {
				card := testCard()
				card.Name = "Gig Night"
				return card
			}(),
			art: ogcard.Art{Hero: photoLike(900, 1200)},
		},
		{
			name:   "names outside Fredoka use the fallback font and drop emoji",
			golden: "non-latin.png",
			card: ogcard.Card{
				Name: "Łódź Śmigły 🎉", Code: "OUT-0B0D2026", Type: "[Ğala / Effect Monster]", Frame: ogcard.Highlight, Owner: "by Agnieszka Ąę",
				Pieces: []ogcard.Piece{
					{Name: "Пиджак шерстяной", Brand: "Ğömlek Atölyesi", Fill: ogcard.Secondary},
					{Name: "Μάλλινο πουλόβερ", Brand: "Ελληνικό", Fill: ogcard.Info},
					{Name: "😎 Sunglasses", Fill: ogcard.Accent},
				},
				Stats: []ogcard.Stat{{Label: "Pieces", Value: "3"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			img := renderer.Render(tt.card, tt.art)

			require.Equal(t, image.Rect(0, 0, ogcard.Width, ogcard.Height), img.Bounds())
			path := filepath.Join("testdata", tt.golden)
			if *update {
				require.NoError(t, os.WriteFile(path, encode(t, img), 0o600))
			}
			want := decode(t, path)
			assert.LessOrEqual(t, differingPixels(want, img), maxDifferingPixels, "render drifted from %s; rerun with -update and look at the image", path)
		})
	}
}

func TestUnitCardVersion(t *testing.T) {
	t.Parallel()

	base := testCard()
	renamed := testCard()
	renamed.Name = "Office Monday"
	newCover := testCard()
	newCover.HeroKey = "outfits/u/other.jpg"

	tests := []struct {
		name string
		a, b ogcard.Card
		same bool
	}{
		{name: "same card, same version", a: base, b: testCard(), same: true},
		{name: "rename changes the version", a: base, b: renamed},
		{name: "new cover changes the version", a: base, b: newCover},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Len(t, tt.a.Version(), 16)
			assert.Equal(t, tt.same, tt.a.Version() == tt.b.Version())
		})
	}
}

func TestUnitRenderStripsUndrawableRunes(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)

	tests := []struct {
		name       string
		got, plain string
	}{
		{name: "emoji", got: "Gig Night 🎉", plain: "Gig Night"},
		{name: "emoji with joiners and variation selectors", got: "👨‍👩‍👧 Gig ❤️ Night", plain: "Gig Night"},
		{name: "CJK", got: "Gig 夜 Night", plain: "Gig Night"},
		{name: "emoji only falls back to untitled", got: "🎉🎉", plain: "Untitled outfit"},
		{name: "empty falls back to untitled", got: "  ", plain: "Untitled outfit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, plain := testCard(), testCard()
			got.Name, plain.Name = tt.got, tt.plain

			assert.Zero(t, differingPixels(renderer.Render(plain, ogcard.Art{}), renderer.Render(got, ogcard.Art{})))
		})
	}
}

func TestUnitGoldenToleranceCatchesMissingText(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)
	art := ogcard.Art{Hero: photoLike(900, 1200)}
	want := renderer.Render(testCard(), art)

	tests := []struct {
		name   string
		mutate func(card *ogcard.Card)
	}{
		{name: "name", mutate: func(card *ogcard.Card) { card.Name = "Office Fridax" }},
		{name: "code", mutate: func(card *ogcard.Card) { card.Code = "" }},
		{name: "owner", mutate: func(card *ogcard.Card) { card.Owner = "" }},
		{name: "piece brand", mutate: func(card *ogcard.Card) { card.Pieces[1].Brand = "" }},
		{name: "stat value", mutate: func(card *ogcard.Card) { card.Stats[2].Value = "3" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			card := testCard()
			tt.mutate(&card)

			assert.Greater(t, differingPixels(want, renderer.Render(card, art)), maxDifferingPixels)
		})
	}
}

// Room for anti-aliasing drift between platforms, well below the ink of one dropped glyph.
const maxDifferingPixels = 60

func newTestRenderer(t *testing.T) *ogcard.Renderer {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "static", "vendor", "fredoka@v17")
	medium, err := os.ReadFile(filepath.Join(dir, "fredoka-500.ttf"))
	require.NoError(t, err)
	bold, err := os.ReadFile(filepath.Join(dir, "fredoka-700.ttf"))
	require.NoError(t, err)
	renderer, err := ogcard.NewRenderer(ogcard.NewRendererInput{Medium: medium, Bold: bold})
	require.NoError(t, err)
	return renderer
}

func testCard() ogcard.Card {
	return ogcard.Card{
		Name:    "Office Friday",
		Code:    "OUT-1A2B3C4D",
		Type:    "[Smart casual / Effect Monster]",
		Frame:   ogcard.Primary,
		Owner:   "by Haseeb",
		HeroKey: "outfits/u/cover.jpg",
		Pieces: []ogcard.Piece{
			{Name: "Navy Unstructured Blazer", Brand: "Suitsupply", ImageKey: "items/u/blazer.png", Fill: ogcard.Secondary},
			{Name: "White Oxford Shirt", Brand: "Uniqlo", Fill: ogcard.Accent},
			{Name: "Stone Chinos", Brand: "Spoke", ImageKey: "items/u/chinos.png", Fill: ogcard.Info},
			{Name: "Brown Suede Loafers", ImageKey: "items/u/loafers.png", Fill: ogcard.Primary},
		},
		More:  1,
		Stats: []ogcard.Stat{{Label: "Pieces", Value: "5"}, {Label: "Colours", Value: "4"}, {Label: "Brands", Value: "4"}},
	}
}

func photoLike(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(40 + x*120/w), G: uint8(60 + y*100/h), B: uint8(140 - y*60/h), A: 255})
		}
	}
	return img
}

func cutOut(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := h / 6; y < h*5/6; y++ {
		for x := w / 5; x < w*4/5; x++ {
			img.Set(x, y, color.NRGBA{R: 58, G: 31, B: 61, A: 255})
		}
	}
	return img
}

func encode(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func decode(t *testing.T, path string) image.Image {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	return img
}

func differingPixels(a, b image.Image) int {
	if a.Bounds() != b.Bounds() {
		return a.Bounds().Dx() * a.Bounds().Dy()
	}
	n := 0
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if channelDelta(a.At(x, y), b.At(x, y)) > 24 {
				n++
			}
		}
	}
	return n
}

func channelDelta(a, b color.Color) int {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	return max(absDiff(ar, br), absDiff(ag, bg), absDiff(ab, bb)) >> 8
}

func absDiff(a, b uint32) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
