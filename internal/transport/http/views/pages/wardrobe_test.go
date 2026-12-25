package pages_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWardrobeSingleGrid(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops"}
	tests := []struct {
		name   string
		filter service.ItemFilter
	}{
		{name: "unfiltered wardrobe"},
		{name: "search", filter: service.ItemFilter{Query: "tee"}},
		{name: "category", filter: service.ItemFilter{Category: "Tops"}},
		{name: "laundry", filter: service.ItemFilter{Due: true}},
		{name: "archive", filter: service.ItemFilter{Archived: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(pages.WardrobeView{Items: []service.Item{tee}, Filter: tt.filter}))
			for _, want := range []string{
				`role="search"`, `aria-keyshortcuts="/"`, `id="wardrobe-grid"`,
				`aria-label="Clothing category"`, `name="category" value="Tops"`, `>Select</button>`,
			} {
				assert.Contains(t, html, want)
			}
			assert.Equal(t, 1, strings.Count(html, fmt.Sprintf(`href="/items/%s"`, tee.ID)))
			for _, obsolete := range []string{
				`id="wardrobe-shelves"`, `aria-label="Wardrobe view"`,
				`x-show="view === 'grid'"`, `@input="view = 'grid'"`,
			} {
				assert.NotContains(t, html, obsolete)
			}
		})
	}
}

func TestUnitWardrobeAddLinksInsteadOfModal(t *testing.T) {
	t.Parallel()

	html := render(t, pages.Wardrobe(pages.WardrobeView{}))
	for _, s := range []string{
		`href="/items/new"`,
		"+ Add Item",
		"📷 Upload First Item",
	} {
		assert.Contains(t, html, s)
	}
	for _, s := range []string{
		"showUpload",
		`id="upload-form"`,
		"AI Analyse",
		"Quick Add",
		"🔗 Add from link",
		`href="/items/from-link"`,
	} {
		assert.NotContains(t, html, s)
	}
}

func TestUnitWardrobeEmptyState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		view pages.WardrobeView
		copy string
		cta  string
	}{
		{
			name: "empty wardrobe",
			view: pages.WardrobeView{},
			copy: "Your wardrobe is empty",
			cta:  "Upload First Item",
		},
		{
			name: "empty archived",
			view: pages.WardrobeView{ShowArchived: true, Filter: service.ItemFilter{Archived: true}},
			copy: "Nothing archived",
			cta:  "Back to closet",
		},
		{
			name: "no matches",
			view: pages.WardrobeView{Filter: service.ItemFilter{Query: "sandals"}},
			copy: "No matches",
			cta:  "Clear filters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))
			beforeGrid, _, found := strings.Cut(html, `id="wardrobe-grid"`)
			require.True(t, found)
			assert.Contains(t, beforeGrid, tt.copy)
			assert.Contains(t, beforeGrid, tt.cta)
		})
	}
}

func TestUnitWardrobeActiveFilters(t *testing.T) {
	t.Parallel()

	values := service.ItemFilterValues{Brands: []string{"H&M", "Uniqlo"}, Swatches: []string{"White"}, Sizes: []service.Size{{System: service.SizeUK, Value: "9"}}}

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
				`name="size" value="uk:9" checked`,
				`href="/wardrobe"`,
				"Filters (1)",
				"Clear filters",
			},
		},
		{
			name: "fit filter keeps favourites and the other way round",
			view: pages.WardrobeView{FilterValues: values, Filter: service.ItemFilter{Fit: service.FitFilterPoor, Favourite: true}},
			want: []string{
				`aria-label="Remove filter: Fit: Fits badly or worse"`,
				`href="/wardrobe?fit=poor"`,
				`href="/wardrobe?fav=1"`,
			},
		},
		{
			name: "fit chips show counts",
			view: pages.WardrobeView{FilterValues: values, Counts: service.FacetCounts{Fit: map[service.FitFilter]int{service.FitFilterGood: 4, service.FitFilterPoor: 2, service.FitFilterUnset: 9}}},
			want: []string{"Fits well+ · 4", "Fits badly or worse · 2", "Not checked · 9", `href="/wardrobe?fit=good"`, `href="/wardrobe?fit=poor"`, `href="/wardrobe?fit=unset"`},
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

func TestUnitWardrobeCategoryCounts(t *testing.T) {
	t.Parallel()

	counts := service.FacetCounts{Category: map[string]int{"Tops": 58, "Shoes": 7}}
	html := render(t, pages.Wardrobe(pages.WardrobeView{Counts: counts, Filter: service.ItemFilter{Category: "Shoes"}}))

	tests := []struct {
		category string
		want     string
	}{
		{category: "Tops", want: "58"},
		{category: "Shoes", want: "7"},
		{category: "Dresses", want: "0"},
	}
	for _, tt := range tests {
		t.Run(tt.category, func(t *testing.T) {
			t.Parallel()

			assert.Regexp(t, fmt.Sprintf(`value="%s"[^>]*>\s*<span[^>]*>\s*%s\s*<span class="tabular-nums opacity-70">%s</span>`, tt.category, tt.category, tt.want), html)
		})
	}
	assert.Regexp(t, `value=""[^>]*>\s*<span[^>]*>\s*All\s*</span>`, html)
}

func TestUnitWardrobeSortSelect(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		filter   service.ItemFilter
		selected string
		want     []string
		missing  []string
	}{
		{
			name:     "default is category",
			filter:   service.ItemFilter{Sort: service.ItemSortCategory},
			selected: `<option value="" selected>Category</option>`,
			want:     []string{`<option value="newest">Newest</option>`, `<option value="least-worn">Least worn</option>`, `<option value="most-worn">Most worn</option>`, `<option value="longest-unworn">Longest unworn</option>`},
			missing:  []string{"Best match"},
		},
		{
			name:     "explicit sort is selected",
			filter:   service.ItemFilter{Sort: service.ItemSortLeastWorn},
			selected: `<option value="least-worn" selected>Least worn</option>`,
			want:     []string{`<option value="">Category</option>`},
		},
		{
			name:     "search text adds best match as the default",
			filter:   service.ItemFilter{Query: "oxford", Sort: service.ItemSortBest},
			selected: `<option value="" selected>Best match</option>`,
			want:     []string{`<option value="category">Category</option>`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(pages.WardrobeView{Filter: tt.filter}))

			assert.Contains(t, html, `<select id="wardrobe-sort" name="sort" form="wardrobe-filters"`)
			assert.Contains(t, html, "change from:#wardrobe-sort")
			assert.Contains(t, html, "delete $event.detail.parameters.sort")
			assert.Contains(t, html, tt.selected)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitWardrobeFilterLinksKeepSort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   string
	}{
		{name: "explicit sort is kept", filter: service.ItemFilter{Brand: "Uniqlo", Sort: service.ItemSortLeastWorn}, want: `href="/wardrobe?sort=least-worn"`},
		{name: "default sort is dropped", filter: service.ItemFilter{Brand: "Uniqlo", Sort: service.ItemSortCategory}, want: `href="/wardrobe"`},
		{name: "best match is dropped with search text", filter: service.ItemFilter{Query: "tee", Brand: "Uniqlo", Sort: service.ItemSortBest}, want: `href="/wardrobe?q=tee"`},
		{name: "category is kept with search text", filter: service.ItemFilter{Query: "tee", Brand: "Uniqlo", Sort: service.ItemSortCategory}, want: `href="/wardrobe?q=tee&amp;sort=category"`},
		{name: "added filters keep sort", filter: service.ItemFilter{Sort: service.ItemSortMostWorn}, want: `href="/wardrobe?sort=most-worn&amp;fit=good"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(pages.WardrobeView{Filter: tt.filter}))

			assert.Contains(t, html, tt.want)
		})
	}
}

func TestUnitWardrobeFilterSheet(t *testing.T) {
	t.Parallel()

	html := render(t, pages.Wardrobe(pages.WardrobeView{FilterValues: service.ItemFilterValues{Brands: []string{"Uniqlo"}}}))

	for _, s := range []string{
		`aria-label="Open filters"`,
		`@click="sheetOpen = !sheetOpen"`,
		`sheetOpen: false`,
		`role="dialog"`,
		`aria-label="Filters"`,
		`@keydown.escape.window="sheetOpen = false"`,
		`x-show="sheetOpen"`,
		">Done</button>",
		`<legend class="text-muted-foreground mb-1.5 text-sm font-semibold tracking-wider uppercase">Brand</legend>`,
		`name="brand" value="Uniqlo"`,
		`name="season" value="winter"`,
	} {
		assert.Contains(t, html, s)
	}
	assert.Equal(t, 2, strings.Count(html, `name="brand"`))
	assert.Equal(t, 1, strings.Count(html, "<select"), "only the sort select")
}

func TestUnitWardrobeLaundryActions(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Linen Shirt", Category: "Tops"}
	oversized := make([]service.Item, service.MaxBulkItems+1)
	tests := []struct {
		name string
		view pages.WardrobeView
		want []string
	}{
		{name: "regular wardrobe", view: pages.WardrobeView{Items: []service.Item{item}}},
		{name: "empty due list", view: pages.WardrobeView{Filter: service.ItemFilter{Due: true}}, want: []string{"All caught up"}},
		{
			name: "filtered due list",
			view: pages.WardrobeView{Items: []service.Item{item}, Filter: service.ItemFilter{Due: true, Category: "Tops"}},
			want: []string{`id="wash-all-shown"`, `hx-confirm="Mark 1 item as washed?"`, `type="hidden" name="ids" value="` + item.ID.String() + `"`, `aria-label="Mark washed: Linen Shirt"`},
		},
		{name: "oversized list", view: pages.WardrobeView{Items: oversized, Filter: service.ItemFilter{Due: true}}, want: []string{"Filter or select up to 500 items"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			html := render(t, pages.Wardrobe(tt.view))
			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			if len(tt.view.Items) != 1 || !tt.view.Filter.Due {
				assert.NotContains(t, html, `id="wash-all-shown"`)
			}
		})
	}
}

func TestUnitWardrobeBulkSelect(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops"}

	tests := []struct {
		name    string
		view    pages.WardrobeView
		want    []string
		notWant []string
	}{
		{
			name: "wardrobe",
			view: pages.WardrobeView{Items: []service.Item{tee}},
			want: []string{
				`id="bulk-items"`, `hx-post="/items/bulk"`, `hx-swap="none"`,
				fmt.Sprintf(`name="ids" value="%s"`, tee.ID), `form="bulk-items"`, `x-model="selected"`,
				`value="archive"`, `value="favourite"`, `value="unfavourite"`, `value="washed"`, `value="delete"`,
				`value="add_seasons"`, `value="remove_seasons"`, `value="set_category"`,
				`panel = panel === 'formality'`, "Formality…", `value="set_formality"`,
				`hx-confirm="Delete the selected items? Their wear history goes too, and they're removed from outfits."`,
				"Select all shown", "bulk-items-done from:body",
			},
			notWant: []string{`value="unarchive"`},
		},
		{
			name:    "archived view restores instead",
			view:    pages.WardrobeView{Items: []service.Item{tee}, ShowArchived: true},
			want:    []string{`value="unarchive"`},
			notWant: []string{`value="archive"`, `value="set_formality"`, "Formality…"},
		},
		{
			name:    "empty wardrobe has nothing to select",
			view:    pages.WardrobeView{},
			notWant: []string{`id="bulk-items"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
