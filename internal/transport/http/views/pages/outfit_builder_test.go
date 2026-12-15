package pages_test

import (
	"regexp"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/pages"
)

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
				`hx-include="#selected-items-list input[name='item_ids'], #outfit-description"`,
				`:disabled="selectedItems.length === 0 || naming"`,
				`aria-label="Name with AI"`,
				`id="outfit-name"`, `id="outfit-description"`,
			},
		},
		{
			name:   "editing keeps the saved name",
			outfit: &service.Outfit{Name: "Office Fit", Description: "Smart"},
			want:   []string{`value="Office Fit"`, ">Smart</textarea>", `aria-label="Name with AI"`},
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
			name: "AI suggestion reuses the shared inputs",
			page: pages.OutfitAISuggestAppliedEvent(nil, "Rainy Commute", "Layers", nil),
			want: append([]string{`x-init="nameEdited = true"`, `id="outfit-name"`, `id="outfit-description"`, `placeholder="What's the vibe?"`}, prefill...),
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
				`hx-include="[name='tags']"`, "tags: []", "tagDraft: &#39;&#39;",
			},
			notWant: []string{`name="occasion"`, "Occasion"},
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

func TestUnitOutfitBuilderLayout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		items   []service.Item
		outfit  *service.Outfit
		want    []string
		notWant []string
		match   []*regexp.Regexp
	}{
		{
			name:  "wide wardrobe and sidebar grid",
			items: builderItems("Tops", "Bottoms"),
			want: []string{
				`lg:grid-cols-builder`, `lg:grid-cols-tiles`, `x-ref="wardrobe"`,
				`id="flatlay"`, `@drop.prevent="dropOnLay()"`,
				`x-show="view === 'lay'"`,
				`id="selected-items-list"`,
			},
			notWant: []string{`flatlay-canvas`, `lg:grid-cols-5`, `sm:grid-cols-4`},
			match: []*regexp.Regexp{
				regexp.MustCompile(`<ol id="selected-items-list"[^>]*x-show="view === 'order'"`),
				regexp.MustCompile(`<button type="button" draggable="true" @dragstart="dragItem = \{ \.\.\.\$el\.dataset \}"[^>]*data-name="Tops item"`),
			},
		},
		{
			name:    "slots only for owned categories",
			items:   builderItems("Tops", "Bottoms", "Accessories"),
			want:    []string{`aria-label="Pick Tops"`, `aria-label="Pick Bottoms"`, `aria-label="Pick Accessories"`},
			notWant: []string{`aria-label="Pick Shoes"`, `aria-label="Pick Outerwear"`, `aria-label="Pick Dresses"`},
		},
		{
			name:    "dresses share the top row",
			items:   builderItems("Dresses", "Tops", "Shoes"),
			want:    []string{`data-row="Tops Dresses"`, `data-row="Shoes"`},
			notWant: []string{`data-row="Tops"`, `data-row="Dresses"`},
		},
		{
			name:    "accessories sit in the side column",
			items:   builderItems("Accessories"),
			want:    []string{`data-side="Accessories"`},
			notWant: []string{`data-row=`},
		},
		{
			name:  "new outfit opens details",
			items: builderItems("Tops"),
			match: []*regexp.Regexp{regexp.MustCompile(`<details id="outfit-details"[^>]*\bopen\b`)},
		},
		{
			name:    "named outfit collapses details",
			items:   builderItems("Tops"),
			outfit:  &service.Outfit{Name: "Office Fit"},
			want:    []string{`<details id="outfit-details"`, `Office Fit`},
			notWant: []string{`<details id="outfit-details" open`},
			match:   []*regexp.Regexp{regexp.MustCompile(`<details id="outfit-details" class="[^"]*">`)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Items: tt.items, Outfit: tt.outfit}))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			for _, re := range tt.match {
				assert.Regexp(t, re, html)
			}
		})
	}
}

func TestUnitOutfitBuilderOutdoorLayers(t *testing.T) {
	t.Parallel()

	yes := true
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Parka", Category: "Outerwear", OutdoorLayer: &yes}
	scarf := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories", AccessoryType: "Scarf"}
	watch := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Watch", Category: "Accessories", AccessoryType: "Watch"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}

	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
		match   []*regexp.Regexp
	}{
		{
			name:  "tiles carry the effective outdoor value",
			input: pages.OutfitBuilderInput{Items: []service.Item{coat, scarf, watch, tee}, HideAccessories: true},
			match: []*regexp.Regexp{
				regexp.MustCompile(`data-name="Parka"[^>]*data-outdoor="true"`),
				regexp.MustCompile(`data-name="Scarf"[^>]*data-outdoor="true"`),
				regexp.MustCompile(`data-name="Watch"[^>]*data-outdoor="false"`),
			},
			want: []string{
				`category = &#39;__outdoor&#39;`, ">Outdoor layer</button>",
				"hideAccessories: true", "Hide accessories", `hx-put="/settings/builder"`, `hx-trigger="hide-accessories-changed"`, `hx-params="hide_accessories"`,
				"Some items are hidden — use a chip or search",
				`data-side="Outdoor layer"`,
				"el.dataset.outdoor === &#39;true&#39;",
				"el.dataset.outdoor !== &#39;true&#39; &amp;&amp; !(this.hideAccessories &amp;&amp; el.dataset.category === &#39;Accessories&#39;)",
			},
		},
		{
			name:    "no outdoor items means no outdoor chip or column",
			input:   pages.OutfitBuilderInput{Items: []service.Item{tee, watch}},
			want:    []string{"hideAccessories: false", `x-show="category === &#39;&#39; &amp;&amp; query === &#39;&#39; &amp;&amp; (false || hideAccessories)"`},
			notWant: []string{">Outdoor layer</button>", `data-side="Outdoor layer"`},
		},
		{
			name:  "editing keeps a selected outdoor coat",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, Outfit: &service.Outfit{Name: "Winter", Items: []service.Item{tee, coat}}},
			want:  []string{`&#34;outdoor&#34;:true`, `data-side="Outdoor layer"`},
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
			for _, re := range tt.match {
				assert.Regexp(t, re, html)
			}
		})
	}
}

func TestUnitOutfitBuilderMobileBar(t *testing.T) {
	t.Parallel()

	bar := regexp.MustCompile(`<div class="[^"]*\bfixed\b[^"]*\bbottom-0\b[^"]*\blg:hidden\b[^"]*"><button type="submit"[^>]*><span x-text=`)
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
			assert.Contains(t, html, "pb-24 lg:grid-cols-builder lg:pb-0")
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
			page: pages.OutfitAISuggestAppliedEvent([]service.Item{tee, jeans}, "Easy", "", map[string]string{tee.ID.String(): "Clean base layer"}),
			want: []string{`&#34;reason&#34;:&#34;Clean base layer&#34;`},
		},
		{
			name:    "items without a reason leave it out",
			page:    pages.OutfitAISuggestAppliedEvent([]service.Item{jeans}, "Easy", "", nil),
			notWant: []string{`reason`},
		},
		{
			name: "builder shows reasons in the order list and under the lay",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}),
			want: []string{
				`<p x-show="item.reason" x-cloak class="text-muted text-xs" x-text="item.reason"></p>`,
				`x-show="view === 'lay' && selectedItems.some(i => i.reason)"`,
				"✨ Why these picks",
				`x-for="item in selectedItems.filter(i => i.reason)"`,
			},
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

	sse := regexp.MustCompile(`<div[^>]*sse-connect="/outfits/ai/events"[^>]*>`)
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
				`@htmx:after-request="if (!$event.detail.successful) { stopAI('aiLoading', 'aiNote'); undo = null }"`,
				`:disabled="aiLoading"`,
				`@htmx:after-request="if (!$event.detail.successful) stopAI('ratingLoading', 'ratingNote')"`,
				`:disabled="selectedItems.length === 0 || ratingLoading"`,
				"Still working, this can take up to a minute…",
				"That took too long. Try again.&#39;; if (flag === &#39;aiLoading&#39;) this.undo = null",
			},
			notWant: []string{`id="ai-spinner"`, `id="rating-spinner"`},
		},
		{
			name: "progress, undo and stale rating are shown",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: builderItems("Tops")}),
			want: []string{
				"&#39;Picking from 1 items&#39;",
				"Asking AI how these pieces work together…",
				"AI replaced your picks",
				`@click="undoSuggestion()"`,
				"Your outfit changed since this rating.",
			},
		},
		{
			name: "suggest failure clears loading and keeps the reason",
			page: pages.OutfitAISuggestErrorEvent("AI is busy"),
			want: []string{`stopAI(&#39;aiLoading&#39;, &#39;aiNote&#39;, &#34;AI is busy&#34;); undo = null`, "AI is busy"},
		},
		{
			name: "rating arrival scrolls into view",
			page: pages.OutfitAIRateAppliedEvent(ai.OutfitRating{Score: 7, Feedback: "Nice"}),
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

func builderItems(categories ...string) []service.Item {
	items := make([]service.Item, len(categories))
	for i, c := range categories {
		items[i] = service.Item{Name: c + " item", Category: c}
	}
	return items
}
