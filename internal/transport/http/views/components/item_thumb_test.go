package components_test

import (
	"bytes"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitItemThumb(t *testing.T) {
	t.Parallel()

	base := components.ItemThumbData{
		ID:       "item-1",
		Name:     "Blue Tee",
		Category: "Tops",
		Brand:    "Uniqlo",
		ImageURL: "/img/blue-tee.jpg",
	}

	tests := []struct {
		name   string
		modify func(d *components.ItemThumbData)
		check  func(t *testing.T, html string)
	}{
		{
			name: "has data-category",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, `data-category="Tops"`)
			},
		},
		{
			name: "name inside link",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Regexp(t, regexp.MustCompile(`<a [^>]*href="/items/item-1"[\s\S]*Blue Tee[\s\S]*</a>`), html)
			},
		},
		{
			name: "no photo no brand",
			modify: func(d *components.ItemThumbData) {
				d.ImageURL = ""
				d.Brand = ""
				d.Category = "Shoes"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, components.CategoryEmoji("Shoes"))
				assert.NotContains(t, html, "<img")
			},
		},
		{
			name: "subtitle joins brand and accessory type",
			modify: func(d *components.ItemThumbData) {
				d.Category = "Accessories"
				d.AccessoryType = "Watch"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "Uniqlo · Watch")
			},
		},
		{
			name: "subtitle is the accessory type without a brand",
			modify: func(d *components.ItemThumbData) {
				d.Brand = ""
				d.AccessoryType = "Belt"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Belt</p>")
			},
		},
		{
			name:   "draft shows badge",
			modify: func(d *components.ItemThumbData) { d.IsDraft = true },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Draft<")
			},
		},
		{
			name: "non draft has no badge",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, ">Draft<")
			},
		},
		{
			name: "empty category has no chip and falls back to neutral emoji",
			modify: func(d *components.ItemThumbData) {
				d.ImageURL = ""
				d.Category = ""
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "rounded-full border-2 border-border px-3 py-1")
				assert.Contains(t, html, components.CategoryEmoji(""))
			},
		},
		{
			name: "no overlay gradient",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "bg-gradient-to-t")
			},
		},
		{
			name: "wear sticker hidden without limit",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "wash me")
			},
		},
		{
			name: "wear sticker hidden before first wear",
			modify: func(d *components.ItemThumbData) {
				d.LaundryThreshold = 5
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "0/5")
			},
		},
		{
			name: "wear count sticker when worn",
			modify: func(d *components.ItemThumbData) {
				d.WearsSinceWash = 2
				d.LaundryThreshold = 5
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "2/5")
				assert.NotContains(t, html, "wash me")
			},
		},
		{
			name: "card has no wear button",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "hx-post")
				assert.Contains(t, html, `id="wear-sticker-item-1"`)
			},
		},
		{
			name: "wash sticker when due",
			modify: func(d *components.ItemThumbData) {
				d.WearsSinceWash = 3
				d.LaundryThreshold = 3
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "wash me!")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := base
			if tt.modify != nil {
				tt.modify(&data)
			}
			var buf bytes.Buffer
			require.NoError(t, components.ItemThumb(data, 0).Render(t.Context(), &buf))
			tt.check(t, buf.String())
		})
	}
}

func TestUnitCategoryEmoji(t *testing.T) {
	t.Parallel()

	tests := []struct {
		category string
		want     string
	}{
		{category: "Tops", want: "👕"},
		{category: "Bottoms", want: "👖"},
		{category: "Shoes", want: "👟"},
		{category: "Outerwear", want: "🧥"},
		{category: "Accessories", want: "👜"},
		{category: "Dresses", want: "👗"},
		{category: "", want: "🧺"},
	}

	for _, tt := range tests {
		t.Run(tt.category, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, components.CategoryEmoji(tt.category))
		})
	}
}
