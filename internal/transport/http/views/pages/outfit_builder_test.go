package pages_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderOptsOutOfHtmxHistory(t *testing.T) {
	t.Parallel()

	html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{}))

	assert.Contains(t, html, `hx-history="false"`)
}

func TestUnitOutfitBuilderBrief(t *testing.T) {
	t.Parallel()

	html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{}))
	assert.Contains(t, html, "What are you dressing for?")
	assert.Contains(t, html, `name="brief" maxlength="300"`)
	assert.NotContains(t, html, `name="brief" maxlength="300" required`)
	assert.Contains(t, html, `#outfit-suggestion-brief`)
}

func TestUnitOutfitBuilderWashBadge(t *testing.T) {
	t.Parallel()

	due := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dirty Tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}}
	fresh := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Clean Tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 3}}
	inWash := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Washing Tee", Category: "Tops", InWash: true, Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}}

	html := render(t, pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: []service.Item{due, fresh, inWash}})))

	assert.Equal(t, 2, strings.Count(html, "wash me!"))
	assert.Contains(t, html, "fresh")
	assert.Contains(t, html, "In the wash")
	assert.NotContains(t, html, "Due a wash")
}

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
				`hx-include="#selected-items-list input[name=&#39;item_ids&#39;], #outfit-description, #outfit-name, #name-outfit-context"`,
				`:disabled="selectedItems.length === 0 || naming"`,
				`aria-label="Suggest a name"`,
				`id="outfit-name"`, `id="outfit-description"`,
			},
		},
		{
			name:   "editing keeps the saved name",
			outfit: &service.Outfit{Name: "Office Fit", Description: "Smart"},
			want:   []string{`value="Office Fit"`, ">Smart</textarea>", `aria-label="Suggest a name"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Outfit: tt.outfit}))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderNamePrefill(t *testing.T) {
	t.Parallel()

	order := `[&#34;Outerwear&#34;,&#34;Tops&#34;,&#34;Dresses&#34;,&#34;Bottoms&#34;,&#34;Shoes&#34;,&#34;Accessories&#34;]`
	prefill := []string{`x-effect="if (!nameEdited) $el.value = defaultName()"`, `@input="nameEdited = true"`}

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		notWant []string
	}{
		{
			name: "new outfit prefills until the name is edited",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{}),
			want: append([]string{"nameEdited: false", order, "defaultName()"}, prefill...),
		},
		{
			name:    "editing never overwrites the saved name",
			page:    pages.OutfitBuilder(pages.OutfitBuilderInput{Outfit: &service.Outfit{Name: "Office Fit"}}),
			want:    append([]string{"nameEdited: true", `value="Office Fit"`}, prefill...),
			notWant: []string{"nameEdited: false"},
		},
		{
			name: "AI name sticks",
			page: pages.OutfitNameInput("Rainy Commute", true),
			want: []string{`x-init="nameEdited = true"`, `hx-swap-oob="true"`, `value="Rainy Commute"`},
		},
		{
			name:    "AI suggestion fills the name and description through the builder",
			page:    pages.OutfitAISuggestAppliedEvent(pages.OutfitAISuggestAppliedInput{Name: "Rainy Commute", Description: "Layers"}),
			want:    []string{`applySuggestion([], &#34;Rainy Commute&#34;, &#34;Layers&#34;)`},
			notWant: []string{`id="outfit-name"`, `id="outfit-description"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderTags(t *testing.T) {
	t.Parallel()

	suggestions := []string{"casual", "date night", "work"}

	tests := []struct {
		name    string
		outfit  *service.Outfit
		want    []string
		notWant []string
	}{
		{
			name: "new outfit has a tag input with suggestions",
			want: []string{
				`id="outfit-tags"`, `<label for="outfit-tags"`, `x-model="tagDraft"`,
				`@keydown.enter.prevent="addTag(tagDraft)"`, `@keydown.comma.prevent="addTag(tagDraft)"`, `@blur="addTag(tagDraft)"`,
				`maxlength="24"`, `type="hidden" name="tags" :value="t"`, `:aria-label="'Remove tag ' + t"`,
				`@click="addTag(&#34;date night&#34;)"`, `x-show="!tags.includes(&#34;date night&#34;) &amp;&amp; tags.length &lt; 8"`,
				`hx-include="[name=&#39;tags&#39;], #selected-items-list input[name=&#39;keep_item_ids&#39;], #outfit-suggestion-brief, #outfit-planned-on"`, "tags: []", "tagDraft: &#39;&#39;",
			},
			notWant: []string{`name="occasion"`, `>Occasion<`},
		},
		{
			name:   "editing seeds the saved tags",
			outfit: &service.Outfit{Name: "Office", Tags: []string{"work", "rainy"}},
			want:   []string{`tags: [&#34;work&#34;,&#34;rainy&#34;]`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Outfit: tt.outfit, Suggestions: suggestions}))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderRows(t *testing.T) {
	t.Parallel()

	yes := true
	parka := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Parka", Category: "Outerwear", OutdoorLayer: &yes}
	scarf := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories", AccessoryType: "Scarf"}
	watch := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Watch", Category: "Accessories", AccessoryType: "Watch"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	dress := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Slip Dress", Category: "Dresses"}
	loose := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Imported Tee"}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Overcoat", Category: "Outerwear", OuterwearType: "Coat"}
	jumper := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Knit", Category: "Outerwear", OuterwearType: "Jumper"}

	tests := []struct {
		name     string
		input    pages.OutfitBuilderInput
		wantRows []string
		want     []string
		notWant  []string
		onceIDs  []uuid.UUID
	}{
		{
			name:     "rows in fixed order",
			input:    pages.OutfitBuilderInput{Items: builderItems("Shoes", "Tops", "Accessories", "Outerwear")},
			wantRows: []string{"Outerwear", "Tops", "Bottoms", "Shoes", "Accessories"},
		},
		{
			name:     "outdoor coats and accessories have separate rows",
			input:    pages.OutfitBuilderInput{Items: []service.Item{tee, parka, scarf, watch}},
			wantRows: []string{"Tops", "Bottoms", "Shoes", "Accessories", "__outdoor", "__outdoor_accessories"},
			want:     []string{">Outdoor layer</h2>", ">Outdoor accessories</h2>"},
		},
		{
			name:     "typed coats go to the outdoor row, jumpers stay in outerwear",
			input:    pages.OutfitBuilderInput{Items: []service.Item{tee, coat, jumper}},
			wantRows: []string{"Outerwear", "Tops", "Bottoms", "Shoes", "__outdoor"},
			want:     []string{`data-search="overcoat   outerwear  coat "`, `data-search="knit   outerwear  jumper "`},
		},
		{
			name:     "no outdoor items means no outdoor row",
			input:    pages.OutfitBuilderInput{Items: []service.Item{tee, watch}},
			wantRows: []string{"Tops", "Bottoms", "Shoes", "Accessories"},
			want:     []string{`<section data-row="__outdoor"`},
		},
		{
			name:     "editing shows rows for picked items the wardrobe lacks",
			input:    pages.OutfitBuilderInput{Items: []service.Item{tee}, Outfit: &service.Outfit{Name: "Winter", Items: []service.Item{tee, parka, dress}}},
			wantRows: []string{"Tops", "Dresses", "Bottoms", "Shoes", "__outdoor"},
			want:     []string{`&#34;outdoor&#34;:true`},
		},
		{
			name:     "uncategorised items go to the Other row",
			input:    pages.OutfitBuilderInput{Items: []service.Item{loose, tee}},
			wantRows: []string{"Tops", "Bottoms", "Shoes", ""},
			want:     []string{">Other</h2>"},
		},
		{
			name:  "row for unowned category present but hidden until an item lands in it",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				`<section data-row="Dresses"`,
				`x-show="rowItems(&#39;Dresses&#39;).length || open === &#39;Dresses&#39; || rowHasPending(&#39;Dresses&#39;)" x-cloak`,
				`x-show="rowItems(&#39;__outdoor&#39;).length || open === &#39;__outdoor&#39; || rowHasPending(&#39;__outdoor&#39;)" x-cloak`,
				`x-show="rowItems(&#39;&#39;).length || open === &#39;&#39; || rowHasPending(&#39;&#39;)" x-cloak`,
			},
		},
		{
			name:    "each wardrobe item rendered once",
			input:   pages.OutfitBuilderInput{Items: []service.Item{tee, parka, scarf, watch, dress, loose}, Outfit: &service.Outfit{Name: "Fit", Items: []service.Item{tee, parka}}},
			onceIDs: []uuid.UUID{tee.ID, parka.ID, scarf.ID, watch.ID, dress.ID, loose.ID},
		},
		{
			name:    "no wardrobe grid",
			input:   pages.OutfitBuilderInput{Items: []service.Item{tee, watch, parka}},
			notWant: []string{`id="builder-items"`, "Hide accessories", "Drag to reorder", `<details id="outfit-details"`, "draggable", "hideAccessories", `view === 'order'`},
		},
		{
			name:    "details always visible",
			input:   pages.OutfitBuilderInput{Items: []service.Item{tee}, Outfit: &service.Outfit{Name: "Office Fit"}},
			want:    []string{`id="outfit-name"`, `id="outfit-description"`, `id="outfit-tags"`, `name="seasons"`},
			notWant: []string{"<details"},
		},
		{
			name:  "empty row CTA",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want:  []string{"+ Choose shoes", `x-show="open === &#39;Shoes&#39;" x-cloak`, "<ul data-picked", `id="selected-items-list"`},
		},
		{
			name:  "preview tiles open their row",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want:  []string{`id="flatlay"`, `@click="openRow(&#39;Tops&#39;)"`, "Tap a piece to change it"},
		},
	}

	rowTag := regexp.MustCompile(`<section data-row="([^"]*)"[^>]*>`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(inTrip(tt.input)))
			var all, visible []string
			for _, m := range rowTag.FindAllStringSubmatch(html, -1) {
				all = append(all, m[1])
				if !strings.Contains(m[0], "x-show=") {
					visible = append(visible, m[1])
				}
			}
			assert.Equal(t, []string{"Outerwear", "Tops", "Dresses", "Bottoms", "Shoes", "Accessories", "", "__outdoor", "__outdoor_accessories"}, all)
			if tt.wantRows != nil {
				assert.Equal(t, tt.wantRows, visible)
			}
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			for _, id := range tt.onceIDs {
				assert.Equal(t, 1, strings.Count(html, fmt.Sprintf(`data-id="%s"`, id)), "item %s", id)
			}
		})
	}
}

func TestUnitOutfitBuilderOutdoorItemsOnlyInOutdoorRow(t *testing.T) {
	t.Parallel()

	yes := true
	parka := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Parka", Category: "Outerwear", OutdoorLayer: &yes}
	jacket := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jacket", Category: "Outerwear"}

	html := render(t, pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: []service.Item{parka, jacket}})))
	_, outerwear, _ := strings.Cut(html, `<section data-row="Outerwear"`)
	outerwear, outdoor, _ := strings.Cut(outerwear, `<section data-row="__outdoor"`)
	assert.Contains(t, outerwear, jacket.ID.String())
	assert.NotContains(t, outerwear, parka.ID.String())
	assert.Contains(t, outdoor, parka.ID.String())
	assert.NotContains(t, outdoor, jacket.ID.String())
}

func TestUnitOutfitBuilderOutdoorAccessoryPicker(t *testing.T) {
	t.Parallel()
	no := false
	items := []struct {
		name, kind, row string
		override        *bool
	}{
		{name: "Beanie", kind: "Hat", row: "__outdoor_accessories"},
		{name: "Wool scarf", kind: "Scarf", row: "__outdoor_accessories"},
		{name: "Gloves", kind: "Gloves", row: "__outdoor_accessories"},
		{name: "Silk scarf", kind: "Scarf", row: "Accessories", override: &no},
		{name: "Watch", kind: "Watch", row: "Accessories"},
	}
	var wardrobe []service.Item
	for _, item := range items {
		wardrobe = append(wardrobe, service.Item{Name: item.name, Category: "Accessories", AccessoryType: item.kind, OutdoorLayer: item.override})
	}

	html := render(t, pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: wardrobe})))

	for _, item := range items {
		t.Run(item.name, func(t *testing.T) {
			_, row, found := strings.Cut(html, fmt.Sprintf(`<section data-row="%s"`, item.row))
			assert.True(t, found)
			row, _, _ = strings.Cut(row, "</section>")
			assert.Contains(t, row, fmt.Sprintf(`aria-label="%s"`, item.name))
		})
	}
}

func TestUnitOutfitBuilderMobileBar(t *testing.T) {
	t.Parallel()

	bar := regexp.MustCompile(`<div data-hide-tabbar class="[^"]*\bfixed\b[^"]*\bbottom-0\b[^"]*\blg:hidden\b[^"]*"><button type="submit"[^>]*><span x-text=`)
	inline := regexp.MustCompile(`<button type="submit" class="[^"]*\bhidden\b[^"]*\blg:inline-flex\b[^"]*"[^>]*>\s*(Create Outfit|Save Changes)`)

	tests := []struct {
		name   string
		outfit *service.Outfit
		want   string
	}{
		{name: "new outfit bar counts items", want: `x-text="&#39;Create outfit (&#39; + selectedItems.length + (selectedItems.length === 1 ? &#39; item)&#39; : &#39; items)&#39;)"`},
		{name: "edit bar saves changes", outfit: &service.Outfit{Name: "Office"}, want: `x-text="&#39;Save changes (&#39; + selectedItems.length + (selectedItems.length === 1 ? &#39; item)&#39; : &#39; items)&#39;)"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops"), Outfit: tt.outfit}))
			assert.Regexp(t, bar, html)
			assert.Regexp(t, inline, html)
			assert.Contains(t, html, tt.want)
			assert.Regexp(t, `<form [^>]*class="[^"]*\bpb-24\b[^"]*\blg:pb-0\b`, html)
		})
	}
}

func TestUnitOutfitBuilderAIReasons(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans", Category: "Bottoms"}

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		notWant []string
	}{
		{
			name: "applied suggestion carries each item's reason",
			page: pages.OutfitAISuggestAppliedEvent(pages.OutfitAISuggestAppliedInput{Items: []service.Item{tee, jeans}, Name: "Easy", Reasons: map[string]string{tee.ID.String(): "Clean base layer"}}),
			want: []string{`&#34;reason&#34;:&#34;Clean base layer&#34;`},
		},
		{
			name:    "items without a reason leave it out",
			page:    pages.OutfitAISuggestAppliedEvent(pages.OutfitAISuggestAppliedInput{Items: []service.Item{jeans}, Name: "Easy"}),
			notWant: []string{`reason`},
		},
		{
			name: "trip builder shows each reason in its row",
			page: pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: builderItems("Tops")})),
			want: []string{`<span x-show="item.reason && !item.ai" x-cloak class="text-muted-foreground block text-xs" x-text="item.reason"></span>`, "✨ AI pick", `x-show="item.ai"`},
		},
		{
			name: "slot canvas lists reasons under the slots",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}),
			want: []string{`id="builder-notes"`, "item in selectedItems.filter(i =&gt; i.ai || i.reason || justAdded.includes(i.id))", `x-text="item.reason"`, "✨ AI pick", `x-show="item.ai"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderAIEventsSwapInPlace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		outfit *service.Outfit
	}{
		{name: "new outfit"},
		{name: "editing an outfit", outfit: &service.Outfit{Name: "Office"}},
	}

	sse := regexp.MustCompile(`<div[^>]*sse-connect="/outfits/ai/events\?mode=suggest"[^>]*>`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops"), Outfit: tt.outfit}))
			tag := sse.FindString(html)
			assert.Contains(t, tag, `sse-swap="message"`)
			assert.Contains(t, tag, `hx-target="this"`, "AI events must swap inside the form, not into the inherited toast target")
		})
	}
}

func TestUnitOutfitBuilderAIFeedback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		notWant []string
	}{
		{
			name: "buttons recover from failed requests and block double clicks",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}),
			want: []string{
				`@click="startSuggest()"`,
				`@htmx:after-request="if (!$event.detail.successful) { stopAI(&#39;aiLoading&#39;, &#39;aiNote&#39;); undo = null }"`,
				`:disabled="aiLoading"`,
				`id="outfit-rating-panel"`,
				`Saving draft…`,
				"Still working, this can take up to a minute…",
				"That took too long. Try again.&#39;; if (flag === &#39;aiLoading&#39;) this.undo = null",
			},
			notWant: []string{`id="ai-spinner"`, `id="rating-spinner"`},
		},
		{
			name: "suggestion progress and undo are shown",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}),
			want: []string{
				"&#39;Picking from 1 items&#39;",
				"'AI added ' + aiAdded",
				"Your outfit already looks complete",
				`@click="undoSuggestion()"`,
			},
		},
		{
			name: "suggest failure clears loading and keeps the reason",
			page: pages.OutfitAISuggestErrorEvent(uuid.Nil, "AI is busy"),
			want: []string{`stopAI(&#39;aiLoading&#39;, &#39;aiNote&#39;, &#34;AI is busy&#34;); undo = null`, "AI is busy"},
		},
		{
			name: "rating arrival scrolls into view",
			page: pages.OutfitAIRateAppliedEvent(service.OutfitRatingResult{Score: 7, Feedback: "Nice"}),
			want: []string{`x-init="ratingArrived($el)"`, `id="rating-result"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderCancelSuggestion(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	request := []string{
		`@outfit-suggest-started="suggestStarted($event.detail.id)"`,
		`id="builder-suggest-cancel"`,
		`hx-post="/outfits/suggest/cancel"`,
		`hx-trigger="builder-suggest-cancel from:body"`,
		`:hx-vals="cancelVals()"`,
	}
	cancel := []string{`@click="cancelSuggest()"`, `:disabled="!aiJob"`, `>Cancel</button>`}
	guard := fmt.Sprintf("if (suggestLive(&#39;%s&#39;)) {", jobID)

	tests := []struct {
		name string
		page templ.Component
		want []string
	}{
		{
			name: "slot canvas can cancel while AI is thinking",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}),
			want: append(append([]string{"aiJob: &#39;&#39;", "aiCancelled: []"}, request...), cancel...),
		},
		{
			name: "trip builder can cancel while AI is thinking",
			page: pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: builderItems("Tops")})),
			want: append(append([]string{`x-show="aiLoading" x-cloak`}, request...), cancel...),
		},
		{
			name: "a cancelled suggestion that finishes late is ignored",
			page: pages.OutfitAISuggestAppliedEvent(pages.OutfitAISuggestAppliedInput{JobID: jobID, Name: "Easy"}),
			want: []string{guard + " stopAI(&#39;aiLoading&#39;, &#39;aiNote&#39;); applySuggestion("},
		},
		{
			name: "a cancelled suggestion that fails late is ignored",
			page: pages.OutfitAISuggestErrorEvent(jobID, "AI is busy"),
			want: []string{guard + " stopAI(&#39;aiLoading&#39;, &#39;aiNote&#39;, &#34;AI is busy&#34;); undo = null }"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderFinishWithAI(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
	}{
		{
			name:  "trip label switches once something is picked and keeps the picks",
			input: inTrip(pages.OutfitBuilderInput{Items: builderItems("Tops", "Shoes")}),
			want: []string{
				`x-text="bagOnly ? &#39;Finish from bag&#39; : (selectedItems.length ? &#39;Finish with AI&#39; : &#39;Dress with AI&#39;)"`,
				"picks and fills what's missing.",
				`<input type="hidden" name="keep_item_ids" :value="item.id">`,
				`applySuggestion(items, name = `,
			},
		},
		{
			name:  "each trip row can suggest one item",
			input: inTrip(pages.OutfitBuilderInput{Items: builderItems("Tops", "Shoes")}),
			want: []string{
				"✨ Suggest one",
				`hx-vals="{&#34;category&#34;:&#34;Shoes&#34;}"`,
				`hx-vals="{&#34;category&#34;:&#34;Tops&#34;}"`,
			},
		},
		{
			name:  "edit mode guards unsaved changes before reviewing an item",
			input: pages.OutfitBuilderInput{Items: builderItems("Tops"), Outfit: &service.Outfit{ID: id}},
			want: []string{
				`@click.prevent="dirty ? (leaveTo = $el.getAttribute('href')) : (location.href = $el.href)"`,
				"Save your outfit changes first?",
				"Save &amp; go",
				fmt.Sprintf(`hx-put="/outfits/%s"`, id),
				`name="return_to" :value="leaveTo" :disabled="!leaveTo"`,
				"Review details",
				"Just added",
			},
		},
		{
			name:    "draft mode autosaves so it links straight through",
			input:   pages.OutfitBuilderInput{Items: builderItems("Tops"), Outfit: &service.Outfit{ID: id}, Draft: true},
			want:    []string{"Review details"},
			notWant: []string{"Save your outfit changes first?", "leaveTo ="},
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
		})
	}
}

func TestUnitOutfitBuilderNoRowOpenByDefault(t *testing.T) {
	t.Parallel()

	html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}))

	assert.Contains(t, html, "open: null,")
	assert.Contains(t, html, "formEl() { return this.$el.closest(&#39;form&#39;) }", "nested x-data scopes change $root, so the form is looked up explicitly")
	assert.NotContains(t, html, "$root.elements")
	assert.NotContains(t, html, "open: &#39;&#39;,")
	assert.NotContains(t, html, "this.open = &#39;&#39;")
}

func TestUnitOutfitAISuggestAppliedMarksAdditions(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops"}
	html := render(t, pages.OutfitAISuggestAppliedEvent(pages.OutfitAISuggestAppliedInput{Items: []service.Item{tee}, Name: "Easy", Reasons: map[string]string{tee.ID.String(): "Clean base"}}))

	assert.Contains(t, html, "applySuggestion(")
	assert.NotContains(t, html, "setSelectedItems(")
}

func TestUnitOutfitBuilderSlotCanvas(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops"}
	collection := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
	}{
		{
			name:  "slots run head to toe with optional ones last",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				`<section id="selected-items" aria-labelledby="builder-outfit-heading"`, `<h2 id="builder-outfit-heading"`,
				"＋ Top", "＋ Shoes", "＋ Accessory", "optional", "tap to choose", "Choosing…",
				"＋ Layer", `aria-label="Add a layer to top"`,
				`:data-stacked="slotItems(&#34;Tops&#34;).length &gt; 1"`,
				`x-text="&#39;+&#39; + (slotItems(&#34;Tops&#34;).length - 1)"`,
				`:aria-label="&#39;Remove &#39; + slotItems(&#34;Tops&#34;)[0]?.name"`,
			},
			notWant: []string{"<section data-row=", `id="flatlay"`, "Not worn lately", "data-not-worn", "+ Choose tops"},
		},
		{
			name:  "outdoor slots collapse to chips unless the weather calls for them",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				"＋ Coat", "＋ Scarf &amp; gloves",
				`x-show="showSlot(&#34;__outdoor&#34;)" x-cloak`,
				`x-show="!showSlot(&#34;__outdoor_accessories&#34;)" x-cloak`,
				"outdoorOpen: false,",
			},
		},
		{
			name:  "cold or wet weather opens the outdoor slots",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, OutdoorOpen: true},
			want:  []string{"outdoorOpen: true,"},
		},
		{
			name:  "picker loads the tapped slot's fragment",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, Collection: &pages.BuilderCollection{ID: collection, Name: "Office"}},
			want: []string{
				`id="builder-picker"`,
				`hx-get="/outfits/new/picker"`,
				`:hx-vals="pickerVals()"`,
				`hx-trigger="builder-picker from:body"`,
				`hx-target="#builder-picker-body"`,
				`max-lg:data-open:flex`,
				`@click="openSlot(&#34;Tops&#34;)"`,
				`data-open-slot="Tops"`,
				fmt.Sprintf(`pickerCollection: &#34;%s&#34;`, collection),
				"only: this.onlyCollection ? &#39;1&#39; : &#39;&#39;",
				`@click="onlyCollection = false; if (picker.slot) openSlot(picker.slot, picker.layer)"`,
				`<form id="builder-picker-query"></form>`,
			},
		},
		{
			name:  "picker keeps focus and selection in step with the slots",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want: []string{
				`x-ref="slot-empty-Tops"`, `x-ref="slot-change-Tops"`, `x-ref="slot-chip-__outdoor"`,
				`:aria-expanded="(picker.slot === &#34;Tops&#34;).toString()"`,
				`@keydown.escape.stop="closePicker()"`, `@keydown.tab="wrapTab($event)"`, `x-ref="pickerBody"`,
				"this.$watch(&#39;itemsKey()&#39;", "builder-picker-refresh",
				"this.slotItems(this.picker.slot).forEach",
				"addEventListener(&#39;change&#39;, e =&gt; { this.desktop = e.matches",
			},
			notWant: []string{"@keydown.escape.window=\"closePicker()\""},
		},
		{
			name:    "mobile dock hides the tab bar and save is the only primary",
			input:   pages.OutfitBuilderInput{Items: []service.Item{tee}},
			want:    []string{`<div data-hide-tabbar class=`, `id="builder-submit-mobile"`},
			notWant: []string{"max-md:dock-above-tabs", `class="text-ink bg-primary border-border rounded-btn shadow-btn hover:bg-primary-hover hover:shadow-btn-hover active:shadow-btn-active inline-flex flex-1`},
		},
		{
			name:  "preselected items still seed the slots",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, Preselected: []service.Item{tee}},
			want:  []string{"data-selected=", "setSelectedItems(JSON.parse($el.dataset.selected))"},
		},
		{
			name:    "trip builder keeps its rows",
			input:   inTrip(pages.OutfitBuilderInput{Items: []service.Item{tee}}),
			want:    []string{`<section data-row="Tops"`, `id="flatlay"`, "max-md:dock-above-tabs"},
			notWant: []string{`data-slot="Tops"`, `id="builder-picker"`, "data-hide-tabbar", "pickFromPicker"},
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
		})
	}
}

func TestUnitOutfitBuilderSlotOrder(t *testing.T) {
	t.Parallel()

	html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{}))

	var slots []string
	for _, m := range regexp.MustCompile(`<section data-slot="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		slots = append(slots, m[1])
	}
	assert.Equal(t, service.BuilderSlots, slots)
	assert.Contains(t, html, `slotRows: {&#34;&#34;:&#34;Accessories&#34;,&#34;Dresses&#34;:&#34;Tops&#34;}`, "dresses share the top slot and uncategorised pieces the accessory slot")
}

func builderItems(categories ...string) []service.Item {
	items := make([]service.Item, len(categories))
	for i, c := range categories {
		items[i] = service.Item{Name: c + " item", Category: c}
	}
	return items
}

func inTrip(in pages.OutfitBuilderInput) pages.OutfitBuilderInput {
	in.Trip = &pages.BuilderTrip{TripID: uuid.Must(uuid.NewV7()), Destination: "Lisbon"}
	return in
}
