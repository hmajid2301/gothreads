package pages_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderNameButton(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		outfit *service.Outfit
		want   []string
	}{
		{
			name: "new outfit",
			want: []string{
				`hx-post="/outfits/name"`,
				`hx-include="#selected-items-list input[name='item_ids'], #outfit-description"`,
				`:disabled="selectedItems.length === 0 || naming"`,
				`aria-label="Name with AI"`,
				`id="outfit-name"`, `id="outfit-description"`,
			},
		},
		{
			name:   "editing keeps the saved name",
			outfit: &service.Outfit{Name: "Office Fit", Description: "Smart"},
			want:   []string{`value="Office Fit"`, ">Smart</textarea>", `aria-label="Name with AI"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(nil, tt.outfit))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderLayout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		items   []service.Item
		outfit  *service.Outfit
		want    []string
		notWant []string
		match   []*regexp.Regexp
	}{
		{
			name:  "wide wardrobe and sidebar grid",
			items: builderItems("Tops", "Bottoms"),
			want: []string{
				`lg:grid-cols-builder`, `lg:grid-cols-tiles`, `x-ref="wardrobe"`,
				`id="flatlay"`, `@drop.prevent="dropOnLay()"`,
				`x-show="view === 'lay'"`,
				`id="selected-items-list"`,
			},
			notWant: []string{`flatlay-canvas`, `lg:grid-cols-5`, `sm:grid-cols-4`},
			match: []*regexp.Regexp{
				regexp.MustCompile(`<ol id="selected-items-list"[^>]*x-show="view === 'order'"`),
				regexp.MustCompile(`<button type="button" draggable="true" @dragstart="dragItem = \{ \.\.\.\$el\.dataset \}"[^>]*data-name="Tops item"`),
			},
		},
		{
			name:    "slots only for owned categories",
			items:   builderItems("Tops", "Bottoms", "Accessories"),
			want:    []string{`aria-label="Pick Tops"`, `aria-label="Pick Bottoms"`, `aria-label="Pick Accessories"`},
			notWant: []string{`aria-label="Pick Shoes"`, `aria-label="Pick Outerwear"`, `aria-label="Pick Dresses"`},
		},
		{
			name:  "dresses share the top row",
			items: builderItems("Dresses", "Tops", "Shoes"),
			want:    []string{`data-row="Tops Dresses"`, `data-row="Shoes"`},
			notWant: []string{`data-row="Tops"`, `data-row="Dresses"`},
		},
		{
			name:  "accessories sit in the side column",
			items: builderItems("Accessories"),
			want:    []string{`data-side="Accessories"`},
			notWant: []string{`data-row=`},
		},
		{
			name:  "new outfit opens details",
			items: builderItems("Tops"),
			match: []*regexp.Regexp{regexp.MustCompile(`<details id="outfit-details"[^>]*\bopen\b`)},
		},
		{
			name:    "named outfit collapses details",
			items:   builderItems("Tops"),
			outfit:  &service.Outfit{Name: "Office Fit"},
			want:    []string{`<details id="outfit-details"`, `Office Fit`},
			notWant: []string{`<details id="outfit-details" open`},
			match:   []*regexp.Regexp{regexp.MustCompile(`<details id="outfit-details" class="[^"]*">`)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(tt.items, tt.outfit))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			for _, re := range tt.match {
				assert.Regexp(t, re, html)
			}
		})
	}
}

func builderItems(categories ...string) []service.Item {
	items := make([]service.Item, len(categories))
	for i, c := range categories {
		items[i] = service.Item{Name: c + " item", Category: c}
	}
	return items
}
