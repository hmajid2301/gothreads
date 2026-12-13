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
			name:    "cover photo replaces the tiles",
			outfit:  service.Outfit{Name: "Walk", Cover: "/cover.jpg", Items: []service.Item{tee}},
			want:    []string{`src="/cover.jpg"`},
			notWant: []string{`src="/img/tee.jpg"`},
		},
		{
			name:   "no cover shows 2x2 tiles",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee, jeans}},
			want:   []string{`src="/img/tee.jpg"`, `src="/img/jeans.jpg"`, "grid-cols-2"},
		},
		{
			name:   "tags show as hashtag chips",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}, Tags: []string{"rainy", "work"}},
			want:   []string{"#rainy", "#work"},
		},
		{
			name:   "cards stretch to the row height with chips on the bottom edge",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee}},
			want:   []string{`class="group flex h-full flex-col`, `flex h-full flex-1 flex-col`, `class="mt-auto flex flex-wrap gap-1.5"`},
		},
		{
			name:    "duplicate categories collapse into a count",
			outfit:  service.Outfit{Name: "Walk", Items: []service.Item{tee, beanie, scarf}},
			want:    []string{"2× Accessories"},
			notWant: []string{"> Accessories <", ">Accessories<"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.outfit.ID = uuid.Must(uuid.NewV7())
			html := render(t, pages.Outfits([]service.Outfit{tt.outfit}, nil, service.OutfitFilter{}))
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
		ID:        uuid.Must(uuid.NewV7()),
		Name:      "Cold Morning Walk",
		CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Items: []service.Item{
			{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg"},
			{Name: "Beanie", Category: "Accessories"},
			{Name: "Scarf", Category: "Accessories"},
		},
	}

	html := render(t, pages.OutfitDetail(outfit, time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)))
	_, body, ok := strings.Cut(html, "<main")
	require.True(t, ok)
	assert.Equal(t, 1, strings.Count(body, "Cold Morning Walk"))
	assert.Contains(t, body, "2× Accessories")
	assert.Contains(t, body, "grid-cols-2")
}

func TestUnitOutfitDetailWear(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		outfit service.Outfit
		want   string
	}{
		{name: "worn several times", outfit: service.Outfit{WornCount: 3, LastWorn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}, want: "Worn 3 times · last 1 Dec"},
		{name: "worn once", outfit: service.Outfit{WornCount: 1, LastWorn: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)}, want: "Worn once · last 20 Nov"},
		{name: "never worn", outfit: service.Outfit{}, want: "Never worn"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.outfit.ID = outfitID
			tt.outfit.Name = "Walk"
			html := render(t, pages.OutfitDetail(tt.outfit, today))
			for _, s := range []string{
				tt.want,
				`id="outfit-worn"`,
				`hx-trigger="calendar-day-changed from:body"`,
				`hx-select="#outfit-worn"`,
				`hx-disinherit="*"`,
				`hx-put="/calendar/days/2026-12-11"`,
				fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;}"`, outfitID),
				`hx-swap="none"`,
				"Wear today",
			} {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitsTagFilter(t *testing.T) {
	t.Parallel()

	counts := []service.TagCount{{Tag: "work", N: 2}, {Tag: "r&b", N: 1}}
	walk := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Walk", Tags: []string{"work"}}

	tests := []struct {
		name    string
		outfits []service.Outfit
		counts  []service.TagCount
		active  string
		want    []string
		notWant []string
	}{
		{
			name:    "active tag is marked and others are links",
			outfits: []service.Outfit{walk},
			counts:  counts,
			active:  "work",
			want: []string{
				`aria-label="Filter by tag"`,
				`href="/outfits?tag=work" hx-get="/outfits?tag=work" hx-select="#outfits-list" hx-target="#outfits-list" hx-swap="outerHTML" hx-push-url="true" aria-current="page"`,
				`href="/outfits?tag=r%26b"`,
				"#r&amp;b",
				"1 #work outfits",
			},
		},
		{
			name:    "no tags hides the filter row",
			outfits: []service.Outfit{walk},
			notWant: []string{`aria-label="Filter by tag"`},
		},
		{
			name:    "empty result for an active tag",
			counts:  counts,
			active:  "travel",
			want:    []string{"No #travel outfits", "Show all outfits"},
			notWant: []string{"No outfits yet"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Outfits(tt.outfits, tt.counts, service.OutfitFilter{Tag: tt.active}))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
