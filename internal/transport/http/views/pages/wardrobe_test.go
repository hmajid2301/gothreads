package pages_test

import (
	"fmt"
	"regexp"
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

			counts := service.FacetCounts{Category: map[string]int{"Tops": 1}}
			html := render(t, pages.Wardrobe(pages.WardrobeView{Items: []service.Item{tee}, Filter: tt.filter, Counts: counts}))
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

func TestUnitWardrobeSwatchBackdrop(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		swatch    string
		luminance *float32
		wantTint  bool
	}{
		{name: "cut-out with a swatch", swatch: "Navy", luminance: new(float32(0.08)), wantTint: true},
		{name: "photo with a background", swatch: "Navy"},
		{name: "cut-out without a swatch", luminance: new(float32(0.08))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", ImageURL: "/images/shirt.png", ColorSwatch: tt.swatch, ImageLuminance: tt.luminance}

			html := render(t, pages.Wardrobe(pages.WardrobeView{Items: []service.Item{item}}))

			assert.Equal(t, tt.wantTint, strings.Contains(html, "bg-swatch-soft-navy"))
			assert.NotContains(t, html, "object-contain p-3", "tint does not change the wardrobe photo crop")
		})
	}
}

func TestUnitWardrobeCleanoutLink(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops"}
	tests := []struct {
		name string
		view pages.WardrobeView
		want bool
	}{
		{name: "wardrobe with items", view: pages.WardrobeView{Items: []service.Item{tee}}, want: true},
		{name: "empty wardrobe", view: pages.WardrobeView{}},
		{name: "archive", view: pages.WardrobeView{Items: []service.Item{tee}, Filter: service.ItemFilter{Archived: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))

			assert.Equal(t, tt.want, regexp.MustCompile(`<a href="/wardrobe/clean-out"[^>]*>\s*<svg[^>]*>.*?</svg>\s*Clean out\s*</a>`).MatchString(html))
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
			copy: "No pieces match",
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

func TestUnitWardrobeNoMatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		view     pages.WardrobeView
		chips    []string
		clearURL string
		missing  []string
	}{
		{
			name:     "filtered wardrobe lists the removable chips",
			view:     pages.WardrobeView{Filter: service.ItemFilter{Category: "Shoes", Swatch: "Navy", NotWorn: true}},
			chips:    []string{"Remove filter: Category: Shoes", "Remove filter: Colour: Navy", "Remove filter: Not worn lately"},
			clearURL: `href="/wardrobe"`,
		},
		{
			name:     "archived search keeps the archive",
			view:     pages.WardrobeView{ShowArchived: true, Filter: service.ItemFilter{Archived: true, Query: "coat"}},
			chips:    []string{"Remove filter: Search: coat"},
			clearURL: `href="/wardrobe?archived=1"`,
			missing:  []string{"Nothing archived"},
		},
		{
			name:     "laundry with another filter",
			view:     pages.WardrobeView{Filter: service.ItemFilter{Due: true, Brand: "Uniqlo"}},
			chips:    []string{"Remove filter: Due for a wash", "Remove filter: Brand: Uniqlo"},
			clearURL: `href="/wardrobe"`,
			missing:  []string{"All caught up"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))
			_, empty, found := strings.Cut(html, `id="wardrobe-empty-state"`)
			require.True(t, found)
			empty, _, _ = strings.Cut(empty, `id="wardrobe-results"`)

			assert.Contains(t, empty, "No pieces match")
			assert.Contains(t, empty, "rounded-card")
			assert.Contains(t, empty, "shadow-card")
			for _, chip := range tt.chips {
				assert.Contains(t, empty, fmt.Sprintf(`aria-label="%s"`, chip))
				assert.Equal(t, 1, strings.Count(html, fmt.Sprintf(`aria-label="%s"`, chip)))
			}
			assert.Contains(t, empty, tt.clearURL)
			assert.Contains(t, empty, "shadow-btn")
			assert.Contains(t, empty, "Clear filters")
			assert.NotContains(t, empty, "gopher")
			assert.NotContains(t, empty, "border-dashed")
			assert.Contains(t, html, `<div id="active-filters" class="`)
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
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
				"Filters · 3",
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
				"Filters · 1",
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
			name:    "no active facets shows no chips and no count",
			view:    pages.WardrobeView{FilterValues: values},
			want:    []string{`id="filters-count">Filters</span>`},
			missing: []string{"Remove filter:", "Filters · 0", "Clear filters"},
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

func TestUnitWardrobeFilterChips(t *testing.T) {
	t.Parallel()

	m := service.Size{System: service.SizeLetter, Value: "M"}
	tests := []struct {
		name   string
		filter service.ItemFilter
		fill   string
		prefix string
		label  string
		aria   string
		extra  string
	}{
		{name: "show only", filter: service.ItemFilter{NotWorn: true}, fill: "bg-info text-ink", prefix: "is", label: "Not worn lately", aria: "Not worn lately"},
		{name: "swatch", filter: service.ItemFilter{Swatch: "Navy"}, fill: "bg-highlight text-ink", prefix: "colour", label: "Navy", aria: "Colour: Navy", extra: "bg-swatch-navy"},
		{name: "free-text colour", filter: service.ItemFilter{Color: "Sky"}, fill: "bg-highlight text-ink", prefix: "colour", label: "Sky", aria: "Colour: Sky"},
		{name: "category", filter: service.ItemFilter{Category: "Tops"}, fill: "bg-secondary text-ink", prefix: "category", label: "Tops", aria: "Category: Tops"},
		{name: "brand", filter: service.ItemFilter{Brand: "Uniqlo"}, fill: "bg-accent text-ink", prefix: "brand", label: "Uniqlo", aria: "Brand: Uniqlo"},
		{name: "size", filter: service.ItemFilter{Size: &m}, fill: "bg-primary-light text-ink", prefix: "size", label: "M", aria: "Size: M"},
		{name: "destination", filter: service.ItemFilter{Archived: true, Destination: "donated"}, fill: "bg-primary-light text-ink", prefix: "went", label: "Donated", aria: "Went: Donated"},
		{name: "search", filter: service.ItemFilter{Query: "oxford"}, fill: "bg-card text-foreground", prefix: "search", label: "&#34;oxford&#34;", aria: "Search: oxford"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}}
			html := render(t, pages.Wardrobe(pages.WardrobeView{Items: items, Filter: tt.filter, ShowArchived: tt.filter.Archived}))
			_, row, found := strings.Cut(html, `id="active-filters"`)
			require.True(t, found)
			row, _, _ = strings.Cut(row, `id="wardrobe-empty-state"`)

			rowTag, _, _ := strings.Cut(row, ">")
			_, rowClasses, _ := strings.Cut(rowTag, `class="`)
			assert.Subset(t, strings.Fields(strings.TrimSuffix(rowClasses, `"`)), []string{"flex-nowrap", "overflow-x-auto", "lg:flex-wrap"})
			assert.Contains(t, row, fmt.Sprintf(`aria-label="Remove filter: %s"`, tt.aria))
			assert.Contains(t, row, tt.fill)
			assert.Contains(t, row, fmt.Sprintf(`<span class="opacity-80">%s ·</span>`, tt.prefix))
			assert.Contains(t, row, fmt.Sprintf("<span>%s</span>", tt.label))
			if tt.extra != "" {
				assert.Contains(t, row, tt.extra)
			}
			assert.Greater(t, strings.LastIndex(row, "Clear filters"), strings.LastIndex(row, "Remove filter:"))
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
		{category: "", want: `<span>All</span>\s*<span[^>]*>65</span>`},
		{category: "Tops", want: `<span>Tops</span>\s*<span[^>]*>58</span>`},
		{category: "Shoes", want: `<span>Shoes</span>\s*<span[^>]*>7</span>`},
	}
	for _, tt := range tests {
		t.Run(tt.category, func(t *testing.T) {
			t.Parallel()

			assert.Regexp(t, fmt.Sprintf(`name="category" value="%s"[^>]*>\s*%s`, tt.category, tt.want), html)
		})
	}
	assert.NotContains(t, html, `value="Dresses"`)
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
			assert.Contains(t, html, "if ($event.detail.parameters[k] === '') delete $event.detail.parameters[k]")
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
		`aria-label="Filters"`,
		`<summary`,
		`name="brand" value="Uniqlo"`,
	} {
		assert.Contains(t, html, s)
	}
	assert.Equal(t, 2, strings.Count(html, `name="brand"`))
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
				"Select all shown", "refreshPending = true; $dispatch('refresh-wardrobe')",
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
