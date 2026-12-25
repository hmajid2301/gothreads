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

func TestUnitWardrobeRailGroups(t *testing.T) {
	t.Parallel()

	collection := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Office capsule"}
	empty := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Empty capsule"}

	tests := []struct {
		name    string
		view    pages.WardrobeView
		want    []string
		pattern []string
		missing []string
	}{
		{
			name: "category rows show counts and hide empty categories",
			view: railView(service.ItemFilter{}),
			pattern: []string{
				rowPattern("category", "", "All", 96),
				rowPattern("category", "Tops", "Tops", 58),
				rowPattern("category", "Shoes", "Shoes", 7),
			},
			want:    []string{`<aside`, `aria-label="Filters"`, `aria-label="Clothing category"`, ">Category</legend>"},
			missing: []string{`value="Dresses"`},
		},
		{
			name: "show only entries are checkboxes with counts",
			view: railView(service.ItemFilter{}),
			pattern: []string{
				checkboxPattern("fav", "1", "★ Favourites", 12),
				checkboxPattern("notworn", "1", "Not worn lately", 32),
				checkboxPattern("wash", "1", "In the wash", 5),
				checkboxPattern("filter", "drafts", "Drafts", 3),
			},
			want:    []string{">Show only</legend>"},
			missing: []string{`name="repair"`},
		},
		{
			name: "an active show only entry stays even with no count",
			view: railView(service.ItemFilter{AtRepair: true}),
			want: []string{`type="checkbox" name="repair" value="1" checked`},
		},
		{
			name: "colour tiles",
			view: railView(service.ItemFilter{Swatch: "Navy"}),
			want: []string{
				">Colour</legend>", "lg:grid-cols-3", `name="swatch" value="Navy" checked`, `name="swatch" value="Grey"`,
				`name="swatch" value=""`, "bg-swatch-navy", "Navy <span", ">14</span>",
			},
		},
		{
			name: "more groups are closed details with option counts",
			view: railView(service.ItemFilter{}),
			want: []string{
				">More</p>",
				`data-facet="brand">`, `data-facet="size">`, `data-facet="material">`,
				`data-facet="season">`, `data-facet="formality">`, `data-facet="pattern">`, `data-facet="fit">`,
				`name="brand" value="Uniqlo"`, `name="size" value="uk:M"`, `name="season" value="winter"`,
				`name="formality" value="none"`, `name="pattern" value="none"`, `name="fit" value="unset"`,
				`type="radio" name="fit" value="" checked`,
			},
			pattern: []string{
				`Brand\s*<span[^>]*>2</span>`,
				`Season\s*<span[^>]*>1</span>`,
				rowPattern("fit", "good", "Fits well+", 4),
			},
			missing: []string{`name="season" value="spring"`, `name="fit" value="poor"`, `data-facet="collection"`, `data-facet="dest"`},
		},
		{
			name: "a set param opens its group",
			view: railView(service.ItemFilter{Brand: "Uniqlo", Fit: service.FitFilterUnset}),
			want: []string{`data-facet="brand" open>`, `data-facet="fit" open>`, `data-facet="size">`, `name="brand" value="Uniqlo" checked`},
		},
		{
			name: "collections with items get a group",
			view: func() pages.WardrobeView {
				v := railView(service.ItemFilter{})
				v.Collections = []service.Collection{collection, empty}
				v.Counts.Collection = map[uuid.UUID]int{collection.ID: 4}
				return v
			}(),
			want:    []string{`data-facet="collection">`, fmt.Sprintf(`name="collection" value="%s"`, collection.ID), "Office capsule"},
			missing: []string{"Empty capsule"},
		},
		{
			name: "archived view adds destination and a way back",
			view: func() pages.WardrobeView {
				v := railView(service.ItemFilter{Archived: true})
				v.ShowArchived = true
				v.DestinationCounts = map[string]int{"sold": 2}
				return v
			}(),
			want:    []string{`data-facet="dest" open>`, `name="dest" value="sold"`, "← Back to wardrobe", `href="/wardrobe"`},
			pattern: []string{rowPattern("dest", "sold", "Sold", 2)},
			missing: []string{"Archived (6) →", `name="dest" value="lost"`},
		},
		{
			name: "archived view lists every category without active counts",
			view: func() pages.WardrobeView {
				v := railView(service.ItemFilter{Archived: true})
				v.ShowArchived = true
				return v
			}(),
			pattern: []string{
				uncountedPattern("radio", "category", "", "All"),
				uncountedPattern("radio", "category", "Dresses", "Dresses"),
				uncountedPattern("radio", "category", "Tops", "Tops"),
				uncountedPattern("checkbox", "repair", "1", "At repair"),
				uncountedPattern("radio", "season", "spring", "Spring"),
				uncountedPattern("radio", "fit", "poor", "Fits badly or worse"),
			},
			missing: []string{">58</span>", ">12</span>", "Navy <span"},
		},
		{
			name:    "wardrobe links to the archive",
			view:    railView(service.ItemFilter{}),
			want:    []string{"Archived (6) →", `href="/wardrobe?archived=1"`},
			missing: []string{"← Back to wardrobe"},
		},
		{
			name:    "no values hides the rail",
			view:    pages.WardrobeView{},
			missing: []string{"<aside", `aria-label="Open filters"`, `id="filters-count"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, p := range tt.pattern {
				assert.Regexp(t, p, html)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, rail(html), s)
			}
		})
	}
}

func TestUnitWardrobeRailFilterState(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	view := railView(service.ItemFilter{
		NotWorn: true, InWash: true, DraftsOnly: true, Fit: service.FitFilterGood, Collection: &id,
		Color: "Off white", Due: true,
	})
	view.Collections = []service.Collection{{ID: id, Name: "Office"}}
	view.Counts.Collection = map[uuid.UUID]int{id: 1}

	html := render(t, pages.Wardrobe(view))
	_, after, found := strings.Cut(html, `id="wardrobe-filter-state"`)
	require.True(t, found)
	state, _, found := strings.Cut(after, "</div>")
	require.True(t, found)

	tests := []struct {
		name   string
		input  string
		inside bool
	}{
		{name: "due", input: `name="due" value="1" type="hidden"`, inside: true},
		{name: "free text colour", input: `name="color" value="Off white" type="hidden"`, inside: true},
		{name: "not worn", input: `name="notworn"`},
		{name: "in the wash", input: `name="wash"`},
		{name: "drafts", input: `name="filter"`},
		{name: "fit", input: `name="fit"`},
		{name: "collection", input: `name="collection"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.inside {
				assert.Contains(t, state, tt.input)
				return
			}
			assert.NotContains(t, state, tt.input)
			assert.Contains(t, html, tt.input)
		})
	}
}

func TestUnitWardrobeHeaderRow(t *testing.T) {
	t.Parallel()

	nine := make([]service.Item, 9)
	for i := range nine {
		nine[i] = service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Tee %d", i), Category: "Tops"}
	}

	tests := []struct {
		name    string
		view    pages.WardrobeView
		want    []string
		missing []string
	}{
		{
			name: "unfiltered wardrobe",
			view: withItems(railView(service.ItemFilter{}), nine[:3]),
			want: []string{
				`>Wardrobe</h1>`, `>· 3</span>`, `placeholder="Search 96 pieces"`, `id="filters-count">Filters</span>`,
				`id="wardrobe-show-count">3 pieces</span>`, `id="wardrobe-count"`, ">3 items<",
			},
		},
		{
			name: "category shows n of m",
			view: withItems(railView(service.ItemFilter{Category: "Tops"}), nine),
			want: []string{`>Tops</h1>`, `>· 9 of 58</span>`, `id="filters-count">Filters · 1</span>`, `id="wardrobe-show-count">9 pieces</span>`},
		},
		{
			name: "category and show only count as filters",
			view: railView(service.ItemFilter{Category: "Tops", Favourite: true, NotWorn: true, Query: "oxford", Sort: service.ItemSortNewest}),
			want: []string{`id="filters-count">Filters · 3</span>`, `id="wardrobe-show-count">0 pieces</span>`},
		},
		{
			name:    "laundry keeps its title",
			view:    withItems(railView(service.ItemFilter{Due: true, Category: "Tops"}), nine[:1]),
			want:    []string{`>Laundry</h1>`, `>· 1</span>`, `id="wardrobe-show-count">1 piece</span>`},
			missing: []string{" of 58"},
		},
		{
			name: "archived keeps its title",
			view: func() pages.WardrobeView {
				v := withItems(railView(service.ItemFilter{Archived: true}), nine[:2])
				v.ShowArchived = true
				return v
			}(),
			want: []string{`>Archived</h1>`, `>· 2</span>`, `placeholder="Search 6 pieces"`},
		},
		{
			name: "oob fragments and grid columns",
			view: withItems(railView(service.ItemFilter{}), nine[:1]),
			want: []string{
				`hx-select-oob="#wardrobe-heading, #wardrobe-count:innerHTML, #wardrobe-select, #active-filters, #filters-count, #wardrobe-show-count, #wardrobe-empty-state, #wardrobe-filter-state"`,
				`hx-select-oob="#wardrobe-heading, #wardrobe-count:innerHTML, #wardrobe-select, #wardrobe-show-count, #wardrobe-empty-state, #wardrobe-rail-body"`,
				"grid-cols-2 gap-5 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-3 xl:grid-cols-4",
				"matchMedia('(min-width: 64rem)')", `:class="selecting && 'lg:pb-48'"`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitWardrobeSheet(t *testing.T) {
	t.Parallel()

	html := render(t, pages.Wardrobe(railView(service.ItemFilter{})))

	for _, s := range []string{
		`aria-label="Open filters"`, `aria-controls="wardrobe-rail"`, `x-ref="openFilters"`,
		`@click="sheetOpen = !sheetOpen; sheetOpen && $nextTick(() => $refs.sheet.focus())"`, `sheetOpen: false`,
		`id="wardrobe-rail"`, `x-ref="sheet"`, `tabindex="-1"`,
		`:role="desktop ? null : 'dialog'"`, `:data-open="sheetOpen"`, `@keydown.escape.window="closeSheet()"`,
		"max-lg:hidden", "max-lg:data-open:flex", "lg:sticky", "lg:top-24", "lg:max-h-rail", "max-lg:max-h-11/12",
		`aria-label="Close filters"`, `x-ref="sheetFirst"`, `x-ref="sheetLast"`, "$refs.sheetLast.focus()", "$refs.sheetFirst.focus()",
		"this.$refs.openFilters?.focus()", `@click="closeSheet()"`, "Show <span",
	} {
		assert.Contains(t, html, s)
	}
	assert.NotContains(t, html, ">Done</button>")
	assert.Equal(t, 1, strings.Count(html, "<aside"))
	assert.Equal(t, 1, strings.Count(html, "<select"), "only the sort select")
}

func railView(filter service.ItemFilter) pages.WardrobeView {
	return pages.WardrobeView{
		Filter: filter,
		FilterValues: service.ItemFilterValues{
			Brands: []string{"Levi's", "Uniqlo"}, Swatches: []string{"Navy", "Grey"},
			Sizes: []service.Size{{System: service.SizeUK, Value: "M"}}, Materials: []string{"Wool"},
		},
		Counts: service.FacetCounts{
			Category:   map[string]int{"Tops": 58, "Bottoms": 31, "Shoes": 7},
			Swatch:     map[string]int{"Navy": 14, "Grey": 6},
			Brand:      map[string]int{"Levi's": 4, "Uniqlo": 9},
			Size:       map[string]int{"uk:M": 11},
			Material:   map[string]int{"Wool": 8},
			Season:     map[string]int{"winter": 5},
			Formality:  map[string]int{"smart": 3, "none": 40},
			Pattern:    map[string]int{"none": 50},
			Fit:        map[service.FitFilter]int{service.FitFilterGood: 4, service.FitFilterPoor: 0, service.FitFilterUnset: 9},
			Favourites: 12, NotWorn: 32, InWash: 5, Drafts: 3, Archived: 6,
		},
	}
}

func rail(html string) string {
	_, after, found := strings.Cut(html, "<aside")
	if !found {
		return html
	}
	section, _, _ := strings.Cut(after, "</aside>")
	return section
}

func withItems(v pages.WardrobeView, items []service.Item) pages.WardrobeView {
	v.Items = items
	return v
}

func rowPattern(name, value, label string, n int) string {
	return fmt.Sprintf(`type="radio" name="%s" value="%s"[^>]*>\s*<span[^>]*>%s</span>\s*<span[^>]*>%d</span>`, name, regexp.QuoteMeta(value), regexp.QuoteMeta(label), n)
}

func uncountedPattern(kind, name, value, label string) string {
	return fmt.Sprintf(`type="%s" name="%s" value="%s"[^>]*>\s*<span>%s</span>\s*</label>`, kind, name, regexp.QuoteMeta(value), regexp.QuoteMeta(label))
}

func checkboxPattern(name, value, label string, n int) string {
	return fmt.Sprintf(`type="checkbox" name="%s" value="%s"[^>]*>\s*<span[^>]*>%s</span>\s*<span[^>]*>%d</span>`, name, value, regexp.QuoteMeta(label), n)
}
