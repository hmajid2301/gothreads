package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/patterns"
)

func TestUnitPreviewCards(t *testing.T) {
	t.Parallel()

	coat := service.Item{Name: "Coat", Category: "Outerwear", OuterwearType: "Coat"}
	tee := service.Item{Name: "Tee", Category: "Tops", ImageURL: "/images/tee.png"}
	dress := service.Item{Name: "Dress", Category: "Dresses"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms", ImageURL: "/images/jeans.png"}
	suit := service.Item{Name: "Suit", Category: "Outerwear", OuterwearType: "Suit"}
	boots := service.Item{Name: "Boots", Category: "Shoes"}
	trainers := service.Item{Name: "Trainers", Category: "Shoes"}
	watch := service.Item{Name: "Watch", Category: "Accessories"}
	belt := service.Item{Name: "Belt", Category: "Accessories"}
	archived := service.Item{Name: "Old Tee", Category: "Tops", Archived: true}
	draft := service.Item{Name: "Draft Jeans", Category: "Bottoms", IsDraft: true}

	tests := []struct {
		name string
		in   OutfitPreviewInput
		want []previewCard
	}{
		{
			name: "head to toe order",
			in:   OutfitPreviewInput{Items: []service.Item{boots, jeans, tee, coat}, Size: PreviewCell},
			want: []previewCard{{Item: coat}, {Item: tee}, {Item: jeans}, {Item: boots}},
		},
		{
			name: "suit counts as a bottom",
			in:   OutfitPreviewInput{Items: []service.Item{boots, suit, tee}, Size: PreviewCell},
			want: []previewCard{{Item: tee}, {Item: suit}, {Item: boots}},
		},
		{
			name: "dress sits between top and bottom",
			in:   OutfitPreviewInput{Items: []service.Item{trainers, dress, coat}, Size: PreviewCell},
			want: []previewCard{{Item: coat}, {Item: dress}, {Item: trainers}},
		},
		{
			name: "slot keeps outfit order",
			in:   OutfitPreviewInput{Items: []service.Item{trainers, tee, boots}, Size: PreviewCell},
			want: []previewCard{{Item: tee}, {Item: trainers}, {Item: boots}},
		},
		{
			name: "accessories hidden when core items exist",
			in:   OutfitPreviewInput{Items: []service.Item{watch, tee, belt}, Size: PreviewCell},
			want: []previewCard{{Item: tee}},
		},
		{
			name: "accessories shown when there are no core items",
			in:   OutfitPreviewInput{Items: []service.Item{watch, belt}, Size: PreviewCell},
			want: []previewCard{{Item: watch}, {Item: belt}},
		},
		{
			name: "photo card comes first",
			in:   OutfitPreviewInput{Items: []service.Item{jeans, tee}, Photo: "/images/me.png", Size: PreviewLarge},
			want: []previewCard{{Photo: "/images/me.png"}, {Item: tee}, {Item: jeans}},
		},
		{
			name: "mini shows no photo card",
			in:   OutfitPreviewInput{Items: []service.Item{tee}, Photo: "/images/me.png", Size: PreviewMini},
			want: []previewCard{{Item: tee}},
		},
		{
			name: "archived and draft items kept",
			in:   OutfitPreviewInput{Items: []service.Item{draft, archived}, Size: PreviewCell},
			want: []previewCard{{Item: archived}, {Item: draft}},
		},
		{
			name: "strip keeps the photo card",
			in:   OutfitPreviewInput{Items: []service.Item{tee}, Photo: "/images/me.png", Size: PreviewStrip},
			want: []previewCard{{Photo: "/images/me.png"}, {Item: tee}},
		},
		{
			name: "emoji cards give way to the main image",
			in:   OutfitPreviewInput{Items: []service.Item{coat, boots}, Photo: "/images/me.png", Size: PreviewCell},
			want: []previewCard{{Photo: "/images/me.png", Fill: true}},
		},
		{
			name: "main image fallback applies at mini",
			in:   OutfitPreviewInput{Items: []service.Item{coat}, Photo: "/images/me.png", Size: PreviewMini},
			want: []previewCard{{Photo: "/images/me.png", Fill: true}},
		},
		{
			name: "emoji cards stay without a main image",
			in:   OutfitPreviewInput{Items: []service.Item{boots, coat}, Size: PreviewCell},
			want: []previewCard{{Item: coat}, {Item: boots}},
		},
		{
			name: "no items with a main image shows the image",
			in:   OutfitPreviewInput{Photo: "/images/me.png", Size: PreviewStrip},
			want: []previewCard{{Photo: "/images/me.png", Fill: true}},
		},
		{
			name: "empty outfit has no cards",
			in:   OutfitPreviewInput{Size: PreviewCell},
			want: []previewCard{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, previewCards(tt.in))
		})
	}
}

func TestUnitPreviewBackdrop(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item service.Item
		want string
	}{
		{name: "solid swatch is softened", item: service.Item{ColorSwatch: "Navy"}, want: "bg-swatch-soft-navy"},
		{name: "two-word swatch", item: service.Item{ColorSwatch: "Light blue"}, want: "bg-swatch-soft-light-blue"},
		{name: "pattern", item: service.Item{ColorSwatch: "Pattern"}, want: "swatch-pattern-soft"},
		{name: "stripes", item: service.Item{ColorSwatch: "Stripes"}, want: "swatch-stripes-soft"},
		{name: "no swatch", item: service.Item{}, want: "bg-photo"},
		{name: "colour text fallback", item: service.Item{Color: "Olive"}, want: "bg-swatch-soft-green"},
		{name: "stored swatch beats colour text", item: service.Item{Color: "Olive", ColorSwatch: "Red"}, want: "bg-swatch-soft-red"},
		{name: "unknown colour text", item: service.Item{Color: "Mystery"}, want: "bg-photo"},
		{name: "white swatch gets the photo tint", item: service.Item{ColorSwatch: "White"}, want: "bg-photo-tint"},
		{name: "ivory colour text gets the photo tint", item: service.Item{Color: "Ivory"}, want: "bg-photo-tint"},
		{name: "off-white colour text gets the photo tint", item: service.Item{Color: "Off-white"}, want: "bg-photo-tint"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, ItemBackdrop(tt.item))
		})
	}
}

func TestUnitItemBackdrop(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item service.Item
		want string
	}{
		{name: "specific pattern with solid swatch", item: service.Item{ColorSwatch: "Navy", Pattern: "stripes"}, want: "bg-swatch-soft-navy pattern-stripes-soft"},
		{name: "pattern swatch resolves a solid base", item: service.Item{ColorSwatch: "Pattern", Color: "navy tartan", Pattern: "check"}, want: "bg-swatch-soft-navy pattern-check-soft"},
		{name: "pattern with no solid colour falls back to ink", item: service.Item{Color: "Mystery", Pattern: "floral"}, want: "bg-pattern-ink-soft pattern-floral-soft"},
		{name: "null pattern keeps the swatch class", item: service.Item{ColorSwatch: "Navy"}, want: "bg-swatch-soft-navy"},
		{name: "none pattern keeps the swatch class", item: service.Item{ColorSwatch: "Navy", Pattern: "none"}, want: "bg-swatch-soft-navy"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, ItemBackdrop(tt.item))
		})
	}
}

func TestUnitPatternBackdropClasses(t *testing.T) {
	t.Parallel()

	tests := make([]struct {
		name  string
		value string
	}, 0, len(patterns.Values))
	for _, v := range patterns.Values {
		if v == "none" {
			continue
		}
		tests = append(tests, struct {
			name  string
			value string
		}{name: v, value: v})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			full := patternClass(tt.value)
			soft := patternSoftClass(tt.value)

			assert.NotEmpty(t, full)
			assert.NotEmpty(t, soft)
			assert.NotEqual(t, full, soft)
		})
	}
}

func TestUnitColourBarPattern(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item service.Item
		want string
	}{
		{name: "patterned item uses the full swatch plus pattern", item: service.Item{ColorSwatch: "Navy", Pattern: "stripes"}, want: "bg-swatch-navy pattern-stripes"},
		{name: "patterned item with no solid colour uses ink", item: service.Item{Color: "Mystery", Pattern: "floral"}, want: "bg-ink pattern-floral"},
		{name: "solid item keeps the swatch class", item: service.Item{ColorSwatch: "Navy"}, want: "bg-swatch-navy"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, colourBarClass(tt.item))
		})
	}
}

func TestUnitStripLayouts(t *testing.T) {
	t.Parallel()

	for n := 1; n <= len(stripLayouts); n++ {
		assert.Len(t, stripLayoutFor(n).lefts, n)
	}
}

func TestUnitPreviewLayouts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		cards    int
		wantRows int
	}{
		{name: "one card", cards: 1, wantRows: 1},
		{name: "two cards", cards: 2, wantRows: 1},
		{name: "three cards", cards: 3, wantRows: 2},
		{name: "four cards", cards: 4, wantRows: 2},
		{name: "five cards", cards: 5, wantRows: 3},
		{name: "six cards", cards: 6, wantRows: 3},
		{name: "twelve cards", cards: 12, wantRows: 6},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Len(t, gridLayoutFor(tt.cards).tops, tt.wantRows)
		})
	}
}
