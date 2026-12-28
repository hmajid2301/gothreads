package components_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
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
			name:   "a light cut-out sits on the deep backdrop with an outline",
			modify: func(d *components.ItemThumbData) { d.PhotoLuminance = new(float32(0.93)) },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "border-b-3 bg-photo-deep")
				assert.Contains(t, html, "photo-cutout")
				assert.NotContains(t, html, "dark:bg-photo")
			},
		},
		{
			name:   "a mid-light cut-out keeps the card in light mode and goes deep in dark mode",
			modify: func(d *components.ItemThumbData) { d.PhotoLuminance = new(float32(0.5)) },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "border-b-3 bg-surface dark:bg-photo-deep")
				assert.Contains(t, html, "photo-cutout")
			},
		},
		{
			name:   "a photo that kept its background keeps the usual backdrop and no outline",
			modify: func(d *components.ItemThumbData) {},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "bg-surface dark:bg-photo")
				assert.NotContains(t, html, "photo-cutout")
			},
		},
		{
			name:   "poor fit shows the word and a re-check link",
			modify: func(d *components.ItemThumbData) { d.Fit = service.FitBadly },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "Fits badly")
				assert.Contains(t, html, `href="/items/item-1#fit"`)
				assert.Contains(t, html, "Re-check")
			},
		},
		{
			name:   "good fit shows no badge",
			modify: func(d *components.ItemThumbData) { d.Fit = service.FitWell },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "Fits well")
				assert.NotContains(t, html, "Re-check")
			},
		},
		{
			name: "no data-category attribute",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "data-category")
			},
		},
		{
			name: "no category pill",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "Tops")
				assert.NotContains(t, html, "bg-cat-tops")
				assert.NotContains(t, html, "rounded-full border-2 border-border px-3 py-1")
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
				assert.Contains(t, html, iconHTML(t, components.CategoryIcon("Shoes")))
				assert.NotContains(t, html, "<img")
			},
		},
		{
			name: "subtitle is the brand only",
			modify: func(d *components.ItemThumbData) {
				d.Brand = "Levi's"
				d.AccessoryType = ""
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Levi&#39;s</p>")
			},
		},
		{
			name: "subtitle is the accessory type without a brand",
			modify: func(d *components.ItemThumbData) {
				d.Brand = ""
				d.AccessoryType = "Bag"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Bag</p>")
			},
		},
		{
			name: "subtitle ignores accessory type when brand is set",
			modify: func(d *components.ItemThumbData) {
				d.Brand = "Levi's"
				d.AccessoryType = "Bag"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Levi&#39;s</p>")
				assert.NotContains(t, html, "Bag")
			},
		},
		{
			name: "subtitle is the outerwear type without a brand",
			modify: func(d *components.ItemThumbData) {
				d.Brand = ""
				d.Category = "Outerwear"
				d.OuterwearType = "Raincoat"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Raincoat</p>")
			},
		},
		{
			name: "subtitle ignores outerwear type when brand is set",
			modify: func(d *components.ItemThumbData) {
				d.Brand = "Levi's"
				d.OuterwearType = "Raincoat"
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">Levi&#39;s</p>")
				assert.NotContains(t, html, "Raincoat")
			},
		},
		{
			name: "no subtitle without brand or accessory type",
			modify: func(d *components.ItemThumbData) {
				d.Brand = ""
				d.AccessoryType = ""
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "text-muted-foreground mt-0.5 truncate text-xs")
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
			name:   "multiple copies show the count badge",
			modify: func(d *components.ItemThumbData) { d.CopyCount = 3 },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "×3")
				assert.NotContains(t, html, ">Draft<")
			},
		},
		{
			name: "copy count and draft badges stack without overlapping",
			modify: func(d *components.ItemThumbData) {
				d.CopyCount = 2
				d.IsDraft = true
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "×2")
				assert.Contains(t, html, ">Draft<")
				assert.Contains(t, html, "flex flex-col items-start gap-1")
				assert.NotContains(t, html, "absolute top-2.5 left-2.5 -rotate-3")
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
				assert.Contains(t, html, iconHTML(t, components.CategoryIcon("")))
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
			name: "no wash sticker when not due",
			modify: func(d *components.ItemThumbData) {
				d.DueWash = false
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "wash me")
			},
		},
		{
			name: "card wrapper has no x-cloak",
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.NotContains(t, html, "x-cloak")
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
				d.DueWash = true
			},
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, "wash me!")
				assert.NotContains(t, html, "5/5")
			},
		},
		{
			name:   "archived note shows under the name",
			modify: func(d *components.ItemThumbData) { d.ArchivedNote = "sold on Vinted" },
			check: func(t *testing.T, html string) {
				t.Helper()
				assert.Contains(t, html, ">sold on Vinted</p>")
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

func TestUnitThumbFromItemDueWash(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		laundry service.Laundry
		inWash  bool
		want    bool
	}{
		{name: "last allowed wear today", laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: today}, want: false},
		{name: "last allowed wear yesterday", laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: today.AddDate(0, 0, -1)}, want: true},
		{name: "worn past the limit today", laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2, LastWorn: today}, want: true},
		{name: "in the wash shows the status badge instead", laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2}, inWash: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Laundry: tt.laundry, InWash: tt.inWash}

			var buf bytes.Buffer
			require.NoError(t, components.ItemThumb(components.ThumbFromItem(item, today), 0).Render(t.Context(), &buf))

			assert.Equal(t, tt.want, strings.Contains(buf.String(), "wash me!"))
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

func iconHTML(t *testing.T, name string) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, components.Icon(name, "h-12 w-12").Render(t.Context(), &buf))
	return buf.String()
}
