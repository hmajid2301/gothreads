package components_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitOutfitUnit(t *testing.T) {
	t.Parallel()

	coat := service.Item{Name: "Wax Jacket", Category: "Outerwear", OuterwearType: "Jacket", ImageURL: "/img/coat.png", ColorSwatch: "Green"}
	jumper := service.Item{Name: "Lambswool Jumper", Category: "Outerwear", OuterwearType: "Jumper", ImageURL: "/img/jumper.png"}
	tee := service.Item{Name: "Oxford Shirt", Category: "Tops"}
	chinos := service.Item{Name: "Chinos", Category: "Bottoms", ImageURL: "/img/chinos.png", ColorSwatch: "Beige"}

	tests := []struct {
		name      string
		in        components.OutfitUnitInput
		wantOrder []string
		want      []string
		notWant   []string
	}{
		{
			name:      "slots run outer, top, bottom, shoes with an empty shoe tile",
			in:        components.OutfitUnitInput{Items: []service.Item{chinos, jumper, coat, tee}, Name: "Weekend"},
			wantOrder: []string{`data-slot="outer layer"`, "/img/coat.png", `data-slot="top"`, ">Oxford Shirt<", `data-slot="bottom"`, "/img/chinos.png", `data-empty-slot="shoes"`},
			want:      []string{`aria-label="Wax Jacket, Oxford Shirt, Chinos"`, "bg-swatch-green", "bg-swatch-beige", "bg-photo-neutral", "bg-photo-empty"},
			notWant:   []string{"/img/jumper.png", "data-more"},
		},
		{
			name:    "one occasion shows in full",
			in:      components.OutfitUnitInput{Items: []service.Item{tee}, Name: "Office", Occasions: []string{"work"}},
			want:    []string{">Office</span>", "work</span>", `title="Office · work"`},
			notWant: []string{"+1"},
		},
		{
			name: "extra occasions collapse to a count and extra outfits to a chip",
			in:   components.OutfitUnitInput{Items: []service.Item{tee}, Name: "Friday", Occasions: []string{"jumma", "lounge", "wfh"}, More: 2},
			want: []string{"jumma +2</span>", `title="Friday · jumma · lounge · wfh"`, "+2 more"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.OutfitUnit(tt.in).Render(t.Context(), &buf))

			html := buf.String()
			assertInOrder(t, html, tt.wantOrder)
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, nw := range tt.notWant {
				assert.NotContains(t, html, nw)
			}
		})
	}
}

func TestUnitOutfitCollageHighlight(t *testing.T) {
	t.Parallel()

	top := service.CoreTop
	var buf bytes.Buffer
	require.NoError(t, components.OutfitCollage(components.OutfitCollageInput{
		Items:     []service.Item{{Name: "Tee", Category: "Tops"}, {Name: "Jeans", Category: "Bottoms"}},
		Highlight: &top,
	}).Render(t.Context(), &buf))

	assert.Equal(t, 1, bytes.Count(buf.Bytes(), []byte("ring-primary")))
	assertInOrder(t, buf.String(), []string{"ring-primary", ">Tee<"})
}
