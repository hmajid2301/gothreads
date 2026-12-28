package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitCard(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	tee := service.Item{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms", ImageURL: "/img/jeans.jpg"}
	beanie := service.Item{Name: "Beanie", Category: "Accessories"}
	scarf := service.Item{Name: "Scarf", Category: "Accessories"}

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		notWant []string
	}{
		{
			name:   "cover photo is the first card",
			outfit: service.Outfit{Name: "Walk", Cover: "/cover.jpg", Items: []service.Item{tee}},
			want:   []string{`src="/cover.jpg"`, `alt="Tee"`},
		},
		{
			name:    "no cover shows a card per item",
			outfit:  service.Outfit{Name: "Walk", Items: []service.Item{tee, jeans}},
			want:    []string{`alt="Tee"`, `alt="Jeans"`, "aspect-100/56"},
			notWant: []string{"grid-cols-2 gap-2 p-3"},
		},
		{
			name:   "tags show as hashtag text",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}, Tags: []string{"rainy", "work"}},
			want:   []string{"#rainy #work"},
		},
		{
			name:   "worn long ago is bold",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}, WornCount: 1, LastWorn: today.AddDate(0, 0, -63)},
			want:   []string{`text-foreground font-semibold">Last worn 63d ago · 1×`},
		},
		{
			name:   "recently worn is muted",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}, WornCount: 2, LastWorn: today.AddDate(0, 0, -3)},
			want:   []string{`text-muted-foreground">Last worn 3d ago · 2×`},
		},
		{
			name:   "never worn is bold",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}},
			want:   []string{`text-foreground font-semibold">Never worn`},
		},
		{
			name:    "manual score sticker names its source for assistive tech",
			outfit:  service.Outfit{Name: "Walk", Items: []service.Item{tee}, ManualRating: new(8), AIRatingScore: new(7)},
			want:    []string{`aria-hidden="true">8/10<`, `<span class="sr-only">Your rating: 8 out of 10</span>`},
			notWant: []string{"AI · 7/10"},
		},
		{
			name:   "ai-only sticker",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}, AIRatingScore: new(7)},
			want:   []string{`aria-hidden="true">AI · 7/10<`, `<span class="sr-only">AI rating: 7 out of 10</span>`},
		},
		{
			name:    "unrated has no sticker",
			outfit:  service.Outfit{Name: "Walk", Items: []service.Item{tee}},
			notWant: []string{"/10<", "out of 10"},
		},
		{
			name:    "cover fills a 3:4 hero above the piece thumbnails",
			outfit:  service.Outfit{Name: "Walk", Cover: "/cover.jpg", Items: []service.Item{tee, jeans}},
			want:    []string{"aspect-3/4", `src="/cover.jpg"`, `title="Tee"`, `title="Jeans"`},
			notWant: []string{"aspect-100/56"},
		},
		{
			name:   "long outfits overflow into a +N thumb",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee, jeans, beanie, scarf, tee, jeans}},
			want:   []string{">+2<", ">+3<"},
		},
		{
			name:   "tags cap at three with a count of the rest",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}, Tags: []string{"a", "b", "c", "d", "e"}},
			want:   []string{"#a #b #c +2"},
		},
		{
			name:    "cards drop item count and category pills",
			outfit:  service.Outfit{Name: "Walk", Items: []service.Item{tee, beanie, scarf}},
			notWant: []string{">3 items", "2× Accessories", "> Accessories <"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.outfit.ID = uuid.Must(uuid.NewV7())
			html := render(t, pages.Outfits(pages.OutfitsView{Outfits: []service.Outfit{tt.outfit}, Today: today}))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailHeader(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		ID:          uuid.Must(uuid.NewV7()),
		Name:        "Cold Morning Walk",
		Description: "Easy layers for the market.",
		Seasons:     []string{"autumn"},
		Tags:        []string{"casual"},
		Items: []service.Item{
			{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg", Brand: "Uniqlo", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}},
			{Name: "Beanie", Category: "Accessories"},
		},
	}

	html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: outfit, Today: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)}))
	_, body, ok := strings.Cut(html, "<main")
	require.True(t, ok)
	assert.Equal(t, 1, strings.Count(body, ">Cold Morning Walk</h1>"), "the name is shown once in the header")
	assert.Contains(t, body, "Easy layers for the market.")
	assert.Contains(t, body, "Autumn")
	assert.Contains(t, body, "#casual")
	assert.Contains(t, body, "wash me")
	assert.Contains(t, body, "Uniqlo")
	assert.Contains(t, body, "Wear today")
	assert.Contains(t, body, "Edit outfit")
	assert.Contains(t, body, fmt.Sprintf(`hx-get="/outfits/%s/rating"`, outfit.ID))
	assert.Contains(t, body, "Delete")
	assert.NotContains(t, body, "2× Accessories")
}

func TestUnitOutfitDetailLastAllowedWear(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		lastWorn time.Time
		want     int
	}{
		{name: "worn today at the limit", lastWorn: today, want: 0},
		{name: "last worn yesterday at the limit", lastWorn: today.AddDate(0, 0, -1), want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: tt.lastWorn}}
			outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Errands", Items: []service.Item{tee}}

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: outfit, Today: today}))

			assert.Equal(t, tt.want, strings.Count(html, ">wash me<"), "flat lay and item list badges")
		})
	}
}

func TestUnitOutfitDetailWear(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		outfit service.Outfit
		want   []string
	}{
		{
			name:   "worn several times",
			outfit: service.Outfit{WornCount: 3, LastWorn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
			want:   []string{"Last worn 1 Dec", "· 3×"},
		},
		{
			name:   "worn today",
			outfit: service.Outfit{WornCount: 4, LastWorn: today},
			want:   []string{"Worn today", "· 4×"},
		},
		{name: "never worn", outfit: service.Outfit{}, want: []string{"Never worn"}},
		{
			name: "worn for occasions",
			outfit: service.Outfit{WornCount: 7, LastWorn: today, Occasions: []service.OccasionCount{
				{Occasion: service.Occasion{Name: "Work"}, Count: 5},
				{Occasion: service.Occasion{Name: "Date"}, Count: 2},
			}},
			want: []string{"Worn for", "Work ×5", "Date ×2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.outfit.ID = outfitID
			tt.outfit.Name = "Walk"
			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: today}))
			if len(tt.outfit.Occasions) == 0 {
				assert.NotContains(t, html, "Worn for")
			}
			for _, s := range append(tt.want,
				`id="outfit-worn"`,
				`hx-trigger="calendar-day-changed from:body"`,
				`hx-select="#outfit-worn"`,
				`hx-disinherit="*"`,
				`hx-put="/calendar/days/2026-12-11"`,
				fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;}"`, outfitID),
				`hx-swap="none"`,
				"Wear today",
			) {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitsLookbook(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	walk := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Walk", Tags: []string{"work"}}
	var tags []service.TagCount
	for i := range 10 {
		tags = append(tags, service.TagCount{Tag: fmt.Sprintf("tag%d", i), N: 10 - i})
	}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chambray Work Shirt", Brand: "Uniqlo", Category: "Tops", ImageURL: "/img/shirt.jpg"}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes"}
	lunch := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Client lunch", Items: []service.Item{boots, shirt}, MatchedItemIDs: []uuid.UUID{shirt.ID}}

	tests := []struct {
		name    string
		view    pages.OutfitsView
		want    []string
		notWant []string
	}{
		{
			name: "rail shows the top eight tags and puts the rest behind more",
			view: pages.OutfitsView{Outfits: []service.Outfit{walk}, Counts: service.OutfitFacetCounts{Tags: tags}, Tab: "all", Today: today},
			want: []string{
				`name="tag" value="tag0"`,
				`name="tag" value="tag7"`,
				`:disabled="!desktop"`,
				`:disabled="desktop"`,
				"+ 2 more tags",
				"+ 4 more tags",
				`aria-label="Search tags"`,
				"10 tags · most used first",
			},
		},
		{
			name:    "few tags need no more button",
			view:    pages.OutfitsView{Outfits: []service.Outfit{walk}, Counts: service.OutfitFacetCounts{Tags: tags[:3]}, Tab: "all", Today: today},
			want:    []string{`name="tag" value="tag2"`},
			notWant: []string{"more tag", `aria-label="Search tags"`},
		},
		{
			name: "selected tags are pinned, checked and shown as removable chips",
			view: pages.OutfitsView{
				Outfits: []service.Outfit{walk}, Counts: service.OutfitFacetCounts{Tags: tags},
				Filter: service.OutfitFilter{Tags: []string{"tag9", "gone"}}, Tab: "all", Today: today,
			},
			want: []string{
				`name="tag" value="tag9" checked`,
				`name="tag" value="gone" checked`,
				`aria-label="Remove filter: Tag: #tag9"`,
				`href="/outfits?tab=all&amp;tag=gone"`,
				"Clear filters",
			},
		},
		{
			name: "season, show only and colour groups carry counts",
			view: pages.OutfitsView{
				Outfits: []service.Outfit{walk}, Season: "winter", Tab: "season", Today: today,
				Counts: service.OutfitFacetCounts{Season: map[string]int{"winter": 3}, Favourites: 2, HasPhoto: 1, Swatch: map[string]int{"Navy": 4}},
			},
			want:    []string{"Any season", "Winter · now", `name="fav" value="1"`, "Has a photo", `name="swatch" value="Navy"`},
			notWant: []string{`name="never"`},
		},
		{
			name: "search shows matching pieces, rings their thumbs and marks the name",
			view: pages.OutfitsView{
				Outfits: []service.Outfit{lunch}, Pieces: []service.Item{shirt},
				Filter: service.OutfitFilter{Q: "chambray"}, Sort: service.SortBestMatch, Tab: "all", Today: today,
			},
			want: []string{
				`placeholder="Search outfits or the pieces in them"`,
				`value="chambray"`,
				`id="outfits-pieces"`,
				`href="/items/` + shirt.ID.String(),
				"in 1 outfit",
				"ring-highlight",
				`">Chambray</mark> Work Shirt`,
				`value="" selected>Best match`,
			},
		},
		{
			name: "segmented control shows the five views",
			view: pages.OutfitsView{Outfits: []service.Outfit{walk}, Tab: "season", Season: "winter", Today: today},
			want: []string{
				`aria-label="Filter outfits"`,
				`href="/outfits?tab=all"`,
				`href="/outfits?fav=1"`,
				`href="/outfits?archived=1"`,
				`href="/outfits?tab=drafts"`,
			},
		},
		{
			name: "tabs keep the other filters",
			view: pages.OutfitsView{Outfits: []service.Outfit{walk}, Tab: "all", Filter: service.OutfitFilter{Tags: []string{"work"}}, Today: today},
			want: []string{`href="/outfits?fav=1&amp;tag=work"`},
		},
		{
			name: "archived tab carries the filter",
			view: pages.OutfitsView{Outfits: []service.Outfit{walk}, Tab: "archived", Today: today},
			want: []string{`name="archived" value="1"`},
		},
		{
			name:    "empty archived view explains itself",
			view:    pages.OutfitsView{Tab: "archived", Today: today},
			want:    []string{"No archived outfits", "Show all outfits"},
			notWant: []string{"No outfits match"},
		},
		{
			name: "sort select carries the current sort",
			view: pages.OutfitsView{Outfits: []service.Outfit{walk}, Tab: "fav", Sort: service.SortMostWorn, Filter: service.OutfitFilter{Favourite: true}, Today: today},
			want: []string{`name="sort"`, `form="outfit-filters"`, `value="worn" selected`},
		},
		{
			name:    "filters with no results offer to clear them",
			view:    pages.OutfitsView{Tab: "all", Filter: service.OutfitFilter{Tags: []string{"travel"}}, Today: today},
			want:    []string{"No outfits match", `href="/outfits?tab=all"`},
			notWant: []string{"No outfits to show"},
		},
		{
			name:    "empty favourites view explains itself",
			view:    pages.OutfitsView{Tab: "fav", Filter: service.OutfitFilter{Favourite: true}, Today: today},
			want:    []string{"No matching outfits", "Show all outfits"},
			notWant: []string{"No outfits match"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Outfits(tt.view))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
