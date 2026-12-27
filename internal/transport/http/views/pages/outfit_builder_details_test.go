package pages_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderDetailsAI(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops"}
	plan := &pages.BuilderPlan{Day: time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)}

	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
		order   []string
	}{
		{
			name:  "name is a full-width field with Suggest inside it",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				`data-name-field`,
				`aria-label="Suggest a name"`,
				`hx-post="/outfits/name"`,
				`hx-include="#selected-items-list input[name=&#39;item_ids&#39;], #outfit-description, #outfit-name, #name-outfit-context"`,
				`:disabled="selectedItems.length === 0 || naming"`,
				`<template x-if="naming">`,
				"Naming…",
			},
			notWant: []string{"AI may use one attached outfit photo", "✨ Name it", `aria-label="Name with AI"`},
			order:   []string{`data-name-field`, `id="outfit-name"`, `aria-label="Suggest a name"`, `id="selected-items"`},
		},
		{
			name:  "occasion, description, tags and seasons fold into Details",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				"<summary", "Details", "Occasion, tags, seasons, notes · all optional",
			},
			order: []string{`id="selected-items"`, `data-builder-details`, `id="outfit-suggestion-brief"`, `id="outfit-description"`, `id="outfit-tags"`, `name="seasons"`, `</details>`},
		},
		{
			name:  "finish with AI is a secondary AI button under the slots",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				"Finish with AI", "Fills the empty slots around what you picked.",
				`@click="startSuggest()"`, `hx-post="/outfits/suggest"`,
				`<template x-if="aiLoading">`, "Thinking…", "What threads sends",
				"AI added ",
			},
			notWant: []string{"Dress with AI", "✨ Finish with AI"},
			order:   []string{`id="selected-items"`, "Finish with AI", `data-builder-details`},
		},
		{
			name:    "weather is one line under the slots, not in the header",
			input:   pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want:    []string{`hx-get="/weather/today"`},
			order:   []string{`id="builder-submit"`, `id="selected-items"`, `id="weather-badge"`},
		},
		{
			name:  "planned day weather sits under the slots too",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, Plan: plan},
			want:  []string{"For Mon 28 Dec"},
			order: []string{`id="builder-submit"`, `id="selected-items"`, `id="weather-badge"`},
		},
		{
			name:  "picker suggestions fire from a trigger outside the swapped body",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				`id="builder-suggest-one"`,
				`hx-trigger="builder-suggest-one from:body"`,
				`:hx-vals="suggestOneVals()"`,
				`@htmx:after-request="if (!$event.detail.successful) { stopAI(&#39;aiLoading&#39;, &#39;aiNote&#39;); undo = null }"`,
				"suggestOne() {",
			},
			order: []string{`id="builder-suggest-one"`, `id="builder-picker-body"`},
		},
		{
			name:  "trip builder keeps its AI section and header weather",
			input: inTrip(pages.OutfitBuilderInput{Items: []service.Item{tee}}),
			want: []string{
				"Dress with AI", `aria-label="Suggest a name"`, "What threads sends",
				"The trip destination, the day you are dressing for and that day",
			},
			notWant: []string{"data-builder-details", `id="builder-suggest-one"`, "✨ Dress with AI"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(tt.input))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assertInOrder(t, html, tt.order)
		})
	}
}

func TestUnitOutfitBuilderDetailsOpen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  pages.OutfitBuilderInput
		isOpen bool
	}{
		{name: "new outfit starts folded", input: pages.OutfitBuilderInput{}},
		{name: "planned day season alone stays folded", input: pages.OutfitBuilderInput{Plan: &pages.BuilderPlan{Day: time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), Season: "winter"}}},
		{name: "saved tags open it", input: pages.OutfitBuilderInput{Outfit: &service.Outfit{ID: uuid.Must(uuid.NewV7()), Tags: []string{"office"}}}, isOpen: true},
		{name: "saved description opens it", input: pages.OutfitBuilderInput{Outfit: &service.Outfit{ID: uuid.Must(uuid.NewV7()), Description: "Smart"}}, isOpen: true},
		{name: "saved seasons open it", input: pages.OutfitBuilderInput{Outfit: &service.Outfit{ID: uuid.Must(uuid.NewV7()), Seasons: []string{"winter"}}}, isOpen: true},
	}

	open := regexp.MustCompile(`<details[^>]*data-builder-details[^>]*\sopen[\s>]`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(tt.input))

			assert.Contains(t, html, "data-builder-details")
			assert.Equal(t, tt.isOpen, open.MatchString(html))
		})
	}
}

func assertInOrder(t *testing.T, html string, parts []string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(html[at:], p)
		if !assert.GreaterOrEqual(t, i, 0, "%q missing or out of order", p) {
			return
		}
		at += i + len(p)
	}
}
