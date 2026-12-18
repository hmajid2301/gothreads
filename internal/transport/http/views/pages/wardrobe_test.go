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

func TestUnitWardrobeShelves(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops", ImageURL: "/images/tee.png"}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Leather Boots", Category: "Shoes"}
	html := render(t, pages.Wardrobe(pages.WardrobeView{Items: []service.Item{tee, boots}}))

	tests := []struct {
		category     string
		count        int
		items        []string
		missingItems []string
	}{
		{category: "Tops", count: 1, items: []string{"Blue Tee"}, missingItems: []string{"Leather Boots"}},
		{category: "Bottoms", count: 0, missingItems: []string{"Blue Tee", "Leather Boots"}},
		{category: "Shoes", count: 1, items: []string{"Leather Boots"}, missingItems: []string{"Blue Tee"}},
		{category: "Outerwear", count: 0, missingItems: []string{"Blue Tee", "Leather Boots"}},
		{category: "Accessories", count: 0, missingItems: []string{"Blue Tee", "Leather Boots"}},
		{category: "Dresses", count: 0, missingItems: []string{"Blue Tee", "Leather Boots"}},
	}
	require.Len(t, tests, len(service.ItemCategories))

	for _, tt := range tests {
		t.Run(tt.category, func(t *testing.T) {
			t.Parallel()

			shelf := shelfHTML(t, html, tt.category)
			assert.Contains(t, shelf, fmt.Sprintf(">%d</span>", tt.count))
			assert.Contains(t, shelf, fmt.Sprintf(`href="/wardrobe?category=%s"`, tt.category))
			assert.Contains(t, shelf, "See all")
			assert.Contains(t, shelf, fmt.Sprintf("+ Add %s", tt.category))
			assert.Contains(t, shelf, `href="/items/new"`)
			for _, item := range tt.items {
				assert.Contains(t, shelf, item)
			}
			for _, item := range tt.missingItems {
				assert.NotContains(t, shelf, item)
			}
		})
	}
}

func TestUnitWardrobeSeeAllArchived(t *testing.T) {
	t.Parallel()

	html := render(t, pages.Wardrobe(pages.WardrobeView{ShowArchived: true, Filter: service.ItemFilter{Archived: true}}))
	shelf := shelfHTML(t, html, "Tops")
	assert.Contains(t, shelf, `href="/wardrobe?category=Tops&amp;archived=1"`)
}

func TestUnitWardrobeToggle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		filter   service.ItemFilter
		wantView string
	}{
		{name: "unfiltered defaults to by type", filter: service.ItemFilter{}, wantView: "type"},
		{name: "search filter starts on the grid", filter: service.ItemFilter{Query: "tee"}, wantView: "grid"},
		{name: "category filter starts on the grid", filter: service.ItemFilter{Category: "Tops"}, wantView: "grid"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(pages.WardrobeView{Filter: tt.filter}))
			for _, s := range []string{
				`x-show="view === 'type'" x-cloak`,
				`x-show="view === 'grid'" x-cloak`,
				`@click="view = 'type'"`,
				`@click="view = 'grid'"`,
				fmt.Sprintf("view: &#39;%s&#39;", tt.wantView),
				`href="/wardrobe/analysis"`,
				`@input="view = 'grid'"`,
				`form="wardrobe-filters"`,
				`hx-trigger="input changed delay:300ms from:#wardrobe-search, change, submit, bulk-items-done from:body"`,
			} {
				assert.Contains(t, html, s)
			}

			beforeSections := beforeViewSections(t, html)
			for _, s := range []string{`role="search"`, `name="q"`, `@input="view = 'grid'"`, `aria-keyshortcuts="/"`} {
				assert.Contains(t, beforeSections, s, "search must be visible outside both view sections")
			}
			assert.Equal(t, 1, strings.Count(html, `role="search"`))
			assert.NotContains(t, gridSectionHTML(t, html), `name="q"`)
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
			beforeSections := beforeViewSections(t, html)
			assert.Contains(t, beforeSections, tt.copy, "empty state must render outside both view sections")
			assert.Contains(t, beforeSections, tt.cta)
			assert.NotContains(t, gridSectionHTML(t, html), tt.copy, "empty state must not be hidden inside the grid section")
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
			view: pages.WardrobeView{FilterValues: values, FitCounts: map[service.FitFilter]int{service.FitFilterGood: 4, service.FitFilterPoor: 2, service.FitFilterUnset: 9}},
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

func shelfHTML(t *testing.T, html, category string) string {
	t.Helper()

	_, rest, ok := strings.Cut(html, fmt.Sprintf(`data-shelf="%s"`, category))
	require.True(t, ok, "missing shelf for %s", category)
	shelf, _, ok := strings.Cut(rest, "</section>")
	require.True(t, ok, "unterminated shelf for %s", category)
	return shelf
}

func beforeViewSections(t *testing.T, html string) string {
	t.Helper()

	prefix, _, ok := strings.Cut(html, `<section id="wardrobe-shelves"`)
	require.True(t, ok, "missing shelves section")
	return prefix
}

func gridSectionHTML(t *testing.T, html string) string {
	t.Helper()

	_, rest, ok := strings.Cut(html, `<section x-show="view === 'grid'"`)
	require.True(t, ok, "missing grid section")
	grid, _, ok := strings.Cut(rest, "</section>")
	require.True(t, ok, "unterminated grid section")
	return grid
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
				`hx-confirm="Delete the selected items? Their wear history goes too, and they're removed from outfits."`,
				"Select all shown", "bulk-items-done from:body",
			},
			notWant: []string{`value="unarchive"`},
		},
		{
			name:    "archived view restores instead",
			view:    pages.WardrobeView{Items: []service.Item{tee}, ShowArchived: true},
			want:    []string{`value="unarchive"`},
			notWant: []string{`value="archive"`},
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
