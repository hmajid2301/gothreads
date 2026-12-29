package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitDayPickerResults(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	pyjamas := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Pyjamas"}
	capsule := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Winter capsule"}
	outfit := func(name string) service.Outfit { return service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: name} }
	flannel, waffle, office := outfit("Flannel PJs"), outfit("Waffle PJs"), outfit("Office")
	office.Favourite = true
	office.LastWorn = day.AddDate(0, 0, -4)
	many := make([]service.Outfit, 11)
	for i := range many {
		many[i] = outfit(fmt.Sprintf("Look %d", i))
	}
	tags := []service.TagCount{{Tag: "work", N: 9}, {Tag: "casual", N: 8}, {Tag: "rain", N: 7}, {Tag: "weekend", N: 6}, {Tag: "date night", N: 5}, {Tag: "pyjamas", N: 4}, {Tag: "gym", N: 2}}

	tests := []struct {
		name    string
		in      pages.DayPaneInput
		want    []string
		missing []string
	}{
		{
			name: "the top five tags show, the rest wait behind more",
			in:   pages.DayPaneInput{Day: day, Outfits: []service.Outfit{office}, Picker: pages.DayPicker{Counts: service.OutfitFacetCounts{Tags: tags, Favourites: 4, NotWornLately: 6}}},
			want: []string{
				`name="tag" value="work"`, `name="tag" value="date night"`, "Date night", "＋ 2 more", `data-more-tags x-show="more" x-cloak`,
				`name="fav" value="1" class="sr-only"> ★ Favourites <span class="font-medium opacity-70">4</span>`, "Not worn lately <span class=\"font-medium opacity-70\">6</span>",
				`<span class="sr-only">Favourite</span>`, "Last worn 4d ago", "1 outfit<",
			},
			missing: []string{"Clear filters", "data-pick-one", "data-tag-hint", "Show all"},
		},
		{
			name: "a picked tag stays in front with its count",
			in: pages.DayPaneInput{Day: day, Outfits: []service.Outfit{office}, Picker: pages.DayPicker{
				Filter: service.OutfitFilter{Tags: []string{"gym"}}, Counts: service.OutfitFacetCounts{Tags: tags},
			}},
			want: []string{`name="tag" value="gym" checked class="sr-only"> Gym <span class="font-medium opacity-70">2</span>`, "＋ 1 more", "Clear filters"},
		},
		{
			name: "a search that looks like a tag offers it",
			in: pages.DayPaneInput{Day: day, Outfits: []service.Outfit{flannel, waffle}, Picker: pages.DayPicker{
				Filter: service.OutfitFilter{Q: "pj"}, Counts: service.OutfitFacetCounts{Tags: tags},
			}},
			want:    []string{"data-tag-hint", `name="tag" value="pyjamas" @change="$refs.search.value = ''"`, "#pyjamas", "4 outfits</span>"},
			missing: []string{"data-pick-one"},
		},
		{
			name: "a tag already on isn't offered again",
			in: pages.DayPaneInput{Day: day, Outfits: []service.Outfit{flannel}, Picker: pages.DayPicker{
				Filter: service.OutfitFilter{Q: "pyj", Tags: []string{"pyjamas"}}, Counts: service.OutfitFacetCounts{Tags: tags},
			}},
			missing: []string{"data-tag-hint"},
		},
		{
			name: "more than three matches offer to pick the least recently worn",
			in: pages.DayPaneInput{Day: day, Week: true, Panel: true, Outfits: many[:4], Picker: pages.DayPicker{
				Filter: service.OutfitFilter{NotWornLately: true},
			}},
			want: []string{
				"data-pick-one", `hx-post="/calendar/entries?panel=1&amp;view=week"`, "Just pick one for me", "Look 0: the least recently worn of these 4",
				fmt.Sprintf(`outfit_ids: [&#34;%s&#34;]`, many[0].ID),
			},
		},
		{
			name:    "three matches don't need picking for you",
			in:      pages.DayPaneInput{Day: day, Outfits: many[:3], Picker: pages.DayPicker{Filter: service.OutfitFilter{Favourite: true}}},
			missing: []string{"data-pick-one"},
		},
		{
			name: "collections fold into the smallest one",
			in: pages.DayPaneInput{Day: day, Outfits: []service.Outfit{flannel, office, waffle}, Picker: pages.DayPicker{
				Memberships: map[uuid.UUID][]uuid.UUID{flannel.ID: {capsule.ID, pyjamas.ID}, waffle.ID: {capsule.ID, pyjamas.ID}, office.ID: {capsule.ID}},
				Counts:      service.OutfitFacetCounts{Collection: map[uuid.UUID]int{capsule.ID: 3, pyjamas.ID: 2}},
				Collections: []service.Collection{capsule, pyjamas},
			}},
			want:    []string{`data-collection="Pyjamas"`, "2 outfits ›", `data-name="Office"`, "shadow-stack"},
			missing: []string{`data-collection="Winter capsule"`, `data-name="Flannel PJs"`},
		},
		{
			name: "a search opens every collection",
			in: pages.DayPaneInput{Day: day, Outfits: []service.Outfit{flannel, waffle}, Picker: pages.DayPicker{
				Filter:      service.OutfitFilter{Q: "flannel"},
				Memberships: map[uuid.UUID][]uuid.UUID{flannel.ID: {pyjamas.ID}, waffle.ID: {pyjamas.ID}},
				Collections: []service.Collection{pyjamas},
			}},
			want:    []string{`data-name="Flannel PJs"`, `data-name="Waffle PJs"`},
			missing: []string{"data-collection="},
		},
		{
			name: "an open collection shows as a chip to close",
			in: pages.DayPaneInput{Day: day, Outfits: []service.Outfit{flannel, waffle}, Picker: pages.DayPicker{
				Filter:      service.OutfitFilter{Collection: &pyjamas.ID},
				Memberships: map[uuid.UUID][]uuid.UUID{flannel.ID: {pyjamas.ID}, waffle.ID: {pyjamas.ID}},
				Collections: []service.Collection{pyjamas},
			}},
			want:    []string{fmt.Sprintf(`name="collection" value="%s" checked`, pyjamas.ID), "▤</span> Pyjamas <span aria-hidden=\"true\">✕", `data-name="Waffle PJs"`},
			missing: []string{"data-collection="},
		},
		{
			name: "past nine the rest wait for show all",
			in:   pages.DayPaneInput{Day: day, Outfits: many},
			want: []string{`x-show="all || 10 &lt; 9"`, "Show all 11"},
		},
		{
			name:    "nothing left says so",
			in:      pages.DayPaneInput{Day: day, Picker: pages.DayPicker{Filter: service.OutfitFilter{Q: "linen"}}},
			want:    []string{"No outfits match.", "0 outfits"},
			missing: []string{"<li"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayPickerResults(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDayPickerForm(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	in := pages.DayPaneInput{Day: day, Week: true, Panel: true, Outfits: []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}}, Picker: pages.DayPicker{Filter: service.OutfitFilter{Q: "suit"}}}

	html := render(t, pages.DayPane(in))

	for _, s := range []string{
		`id="day-picker-filters" role="search" hx-get="/calendar/days/2026-12-30/outfits?panel=1&amp;view=week" hx-target="#day-picker-results"`,
		`hx-trigger="input changed delay:250ms from:#day-picker-q, change from:#day-picker-results, submit"`,
		`name="q" value="suit" x-ref="search" placeholder="Search names, pieces or #tags" aria-label="Search outfits"`,
		`$dispatch(&#39;picker-filters&#39;`, `id="day-picker-results"`, `:hx-vals="JSON.stringify({ ...pickerFilters, today })"`,
	} {
		assert.Contains(t, html, s)
	}
	assert.Equal(t, 1, strings.Count(html, `id="day-picker-q"`))
}
