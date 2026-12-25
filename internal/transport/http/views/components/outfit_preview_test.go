package components_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitSoftSwatchClass(t *testing.T) {
	t.Parallel()

	for _, name := range colours.Swatches {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.NotEmpty(t, components.SoftSwatchClass(name))
		})
	}
}

func TestUnitOutfitPreview(t *testing.T) {
	t.Parallel()

	outfit := []service.Item{
		{Name: "Watch", Category: "Accessories", ImageURL: "/img/watch.png"},
		{Name: "Trainers", Category: "Shoes", ImageURL: "/img/trainers.png"},
		{Name: "Jeans", Category: "Bottoms", ImageURL: "/img/jeans.png", ColorSwatch: "Blue"},
		{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.png"},
		{Name: "Jacket", Category: "Outerwear", ImageURL: "/img/jacket.png"},
		{Name: "Belt", Category: "Accessories", ImageURL: "/img/belt.png"},
	}

	tests := []struct {
		name      string
		in        components.OutfitPreviewInput
		wantOrder []string
		want      []string
		notWant   []string
	}{
		{
			name:      "six items show the four core items",
			in:        components.OutfitPreviewInput{Items: outfit, Size: components.PreviewCell},
			wantOrder: []string{`alt="Jacket"`, `alt="Tee"`, `alt="Jeans"`, `alt="Trainers"`},
			want:      []string{"bg-swatch-soft-blue", "object-contain", "w-52/100"},
			notWant:   []string{`alt="Watch"`, `alt="Belt"`, "+"},
		},
		{
			name:      "photo card leads",
			in:        components.OutfitPreviewInput{Items: outfit[3:5], Photo: "/img/me.png", Size: components.PreviewLarge},
			wantOrder: []string{"/img/me.png", `alt="Jacket"`, `alt="Tee"`},
			want:      []string{"object-cover"},
		},
		{
			name:    "missing image shows category emoji",
			in:      components.OutfitPreviewInput{Items: []service.Item{{Name: "Chinos", Category: "Bottoms"}}, Size: components.PreviewMedium},
			want:    []string{"👖", `aria-label="Chinos"`},
			notWant: []string{"<img"},
		},
		{
			name: "zigzag column",
			in:   components.OutfitPreviewInput{Items: outfit, Size: components.PreviewMini, Zigzag: true},
			want: []string{"aspect-100/216", "w-18/25", "right-0", "rounded-md"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.OutfitPreview(tt.in).Render(t.Context(), &buf))

			body := buf.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, body, s)
			}
			assertInOrder(t, body, tt.wantOrder)
		})
	}
}

func TestUnitOutfitColourBar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		items   []service.Item
		want    []string
		notWant []string
	}{
		{
			name: "one segment per core item at full strength",
			items: []service.Item{
				{Category: "Shoes", ColorSwatch: "Brown"},
				{Category: "Tops", Color: "Striped navy"},
				{Category: "Accessories", ColorSwatch: "Red"},
				{Category: "Bottoms"},
			},
			want:    []string{`aria-hidden="true"`, "swatch-stripes", "bg-swatch-brown", "bg-surface"},
			notWant: []string{"bg-swatch-red", "soft"},
		},
		{name: "empty outfit renders nothing"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.OutfitColourBar(tt.items).Render(t.Context(), &buf))

			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, buf.String(), s)
			}
			if len(tt.items) == 0 {
				assert.Empty(t, buf.String())
			}
		})
	}
}

func TestUnitCollectionColourBar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []service.Item
		want  []string
	}{
		{
			name: "each colour once, most common first, accessories included",
			items: []service.Item{
				{Category: "Tops", ColorSwatch: "White"},
				{Category: "Bottoms", ColorSwatch: "Navy"},
				{Category: "Accessories", Color: "navy"},
				{Category: "Shoes"},
				{Category: "Outerwear", ColorSwatch: "Navy"},
				{Category: "Tops", Color: "Striped navy"},
			},
			want: []string{"bg-swatch-navy", "bg-swatch-white", "swatch-stripes"},
		},
		{name: "no colours renders nothing", items: []service.Item{{Category: "Tops"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.CollectionColourBar(tt.items).Render(t.Context(), &buf))

			if len(tt.want) == 0 {
				assert.Empty(t, buf.String())
				return
			}
			assert.Equal(t, len(tt.want), strings.Count(buf.String(), "flex-1"))
			assert.NotContains(t, buf.String(), "bg-surface")
			assertInOrder(t, buf.String(), tt.want)
		})
	}
}

func assertInOrder(t *testing.T, body string, parts []string) {
	t.Helper()

	last := -1
	for _, p := range parts {
		idx := strings.Index(body, p)
		require.GreaterOrEqual(t, idx, 0, "missing %s", p)
		assert.Greater(t, idx, last, "%s out of order", p)
		last = idx
	}
}
