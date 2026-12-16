package pages_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWardrobeInsights(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops", ImageURL: "/images/tee.png", WearCount: 4}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old Jeans", Category: "Bottoms"}

	tests := []struct {
		name  string
		stats service.WardrobeStats
		want  []string
	}{
		{
			name:  "most worn row has an image thumbnail",
			stats: service.WardrobeStats{TotalItems: 2, MostWorn: []service.Item{tee}},
			want: []string{
				fmt.Sprintf(`href="/items/%s"`, tee.ID), `<img src="/images/tee.png?w=480" alt=""`, "h-6 w-6", "Blue Tee",
			},
		},
		{
			name:  "least worn row without an image shows the category emoji",
			stats: service.WardrobeStats{TotalItems: 2, LeastWorn: []service.Item{jeans}},
			want:  []string{fmt.Sprintf(`href="/items/%s"`, jeans.ID), "h-6 w-6", "👖", "Old Jeans"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.WardrobeStats(tt.stats))
			common := []string{
				`id="wardrobe-stats"`,
				`<button type="button"`,
				`aria-controls="wardrobe-insights"`,
				`:aria-expanded="open"`,
				"Insights",
				`x-data="{ open: localStorage.getItem('wardrobeInsightsOpen') === null ? matchMedia('(min-width: 48rem)').matches : localStorage.getItem('wardrobeInsightsOpen') === '1' }"`,
				`@click="open = !open; localStorage.setItem('wardrobeInsightsOpen', open ? '1' : '0')"`,
				`id="wardrobe-insights" x-show="open" x-cloak`,
				`id="wardrobe-analysis"`,
				"Most worn",
			}
			for _, s := range append(common, tt.want...) {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitWardrobeActiveFilters(t *testing.T) {
	t.Parallel()

	values := service.ItemFilterValues{Brands: []string{"H&M", "Uniqlo"}, Colors: []string{"Off white"}, Sizes: []service.Size{{System: service.SizeUK, Value: "9"}}}

	tests := []struct {
		name    string
		view    pages.WardrobeView
		want    []string
		missing []string
	}{
		{
			name: "brand with ampersand keeps the other filters",
			view: pages.WardrobeView{FilterValues: values, Filter: service.ItemFilter{Query: "tee", Category: "Tops", Brand: "H&M", Color: "Off white"}},
			want: []string{
				`aria-label="Remove filter: Brand: H&amp;M"`,
				`href="/wardrobe?category=Tops&amp;color=Off+white&amp;q=tee"`,
				`aria-label="Remove filter: Colour: Off white"`,
				`href="/wardrobe?brand=H%26M&amp;category=Tops&amp;q=tee"`,
				"Filters (2)",
			},
		},
		{
			name: "due chip keeps archived and the query",
			view: pages.WardrobeView{FilterValues: values, ShowArchived: true, Filter: service.ItemFilter{Due: true, Query: "x", Archived: true}},
			want: []string{
				`aria-label="Remove filter: Due for a wash"`,
				`href="/wardrobe?archived=1&amp;q=x"`,
			},
		},
		{
			name: "last chip removed links to the bare wardrobe",
			view: pages.WardrobeView{FilterValues: values, Filter: service.ItemFilter{Size: &service.Size{System: service.SizeUK, Value: "9"}}},
			want: []string{
				`aria-label="Remove filter: Size: UK 9"`,
				`<option value="uk:9" selected>UK 9</option>`,
				`href="/wardrobe"`,
				"Filters (1)",
				"Clear filters",
			},
		},
		{
			name:    "no active facets shows no chips and no count",
			view:    pages.WardrobeView{FilterValues: values},
			want:    []string{`id="filters-count">Filters</span>`},
			missing: []string{"Remove filter:", "(0)", "Clear filters"},
		},
		{
			name:    "no facet values hides the filters button",
			view:    pages.WardrobeView{},
			missing: []string{`aria-label="Open filters"`, `id="filters-count"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))
			for _, s := range append([]string{`id="active-filters"`}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitWardrobeFilterSheet(t *testing.T) {
	t.Parallel()

	html := render(t, pages.Wardrobe(pages.WardrobeView{FilterValues: service.ItemFilterValues{Brands: []string{"Uniqlo"}}}))

	for _, s := range []string{
		`aria-label="Open filters"`,
		`@click="sheetOpen = true"`,
		`sheetOpen: false`,
		`desktop: matchMedia('(min-width: 48rem)').matches`,
		`x-show="sheetOpen || desktop"`,
		`role="dialog"`,
		`aria-label="Filters"`,
		`@keydown.escape.window="sheetOpen = false"`,
		`x-show="sheetOpen"`,
		">Done</button>",
	} {
		assert.Contains(t, html, s)
	}
	assert.Equal(t, 1, strings.Count(html, `name="brand"`))
	assert.Regexp(t, `<button[^>]*aria-label="Open filters"[^>]*class="[^"]*\bmd:hidden\b`, html)
}
