package pages

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitOutfitRatingPanel(t *testing.T) {
	t.Parallel()
	id := uuid.Must(uuid.NewV7())
	rated := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		status string
		want   string
		poll   bool
	}{
		{status: service.JobStatusQueued, want: "Queued", poll: true},
		{status: service.JobStatusProcessing, want: "Rating…", poll: true},
		{status: service.JobStatusFailed, want: "Could not re-rate"},
		{status: service.JobStatusCompleted, want: "Re-rate"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			t.Parallel()
			in := OutfitRatingPanelInput{OutfitID: id, ItemIDs: []uuid.UUID{other}, State: service.OutfitRatingState{
				Attempt: &service.JobSnapshot{Status: tc.status, ErrorMessage: "Could not re-rate"},
				Rating:  &service.OutfitRatingResult{V: 2, Score: 8, Feedback: "Good fit. Swap the shoes.", Strengths: []string{"Nice colours"}, Improvements: []string{"Swap shoes"}, ItemIDs: []uuid.UUID{rated}},
			}}
			var out bytes.Buffer

			require.NoError(t, OutfitRatingPanel(in).Render(t.Context(), &out))

			html := out.String()
			assert.Contains(t, html, tc.want)
			assert.Contains(t, html, `<p x-show="!showReview" x-cloak class="text-foreground line-clamp-2 min-w-0 flex-1 text-sm">Good fit.</p>`)
			assert.Contains(t, html, `<span aria-hidden="true" class="text-success">✓</span>`)
			assert.Contains(t, html, "Good fit. Swap the shoes.")
			assert.Contains(t, html, "Nice colours")
			assert.Contains(t, html, "Swap shoes")
			assert.Contains(t, html, "Based on item details only.")
			assert.Contains(t, html, "Rated before your latest changes.")
			if tc.poll {
				assert.Contains(t, html, fmt.Sprintf(`hx-get="/outfits/%s/rating?fresh=1" hx-trigger="every 2s"`, id))
			} else {
				assert.NotContains(t, html, `hx-trigger="every 2s"`)
			}

			in.Builder = true
			out.Reset()
			require.NoError(t, OutfitRatingPanel(in).Render(t.Context(), &out))
			html = out.String()
			assert.NotContains(t, html, " else")
			if tc.poll {
				assert.Contains(t, html, `aria-busy="true"`)
				assert.Contains(t, html, `/rating/cancel/`)
				assert.NotContains(t, html, `:disabled=`)
				assert.Contains(t, html, fmt.Sprintf(`hx-get="/outfits/%s/rating?builder=1&amp;fresh=1"`, id))
			} else {
				assert.Contains(t, html, `:disabled="selectedItems.length === 0"`)
			}
		})
	}
}

func TestUnitOutfitRatingPanelUnrated(t *testing.T) {
	t.Parallel()

	in := OutfitRatingPanelInput{OutfitID: uuid.Must(uuid.NewV7()), ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}}
	var out bytes.Buffer

	require.NoError(t, OutfitRatingPanel(in).Render(t.Context(), &out))

	html := out.String()
	assert.Contains(t, html, "Get an AI rating")
	assert.Contains(t, html, "Up to 8 photos total")
	assert.Contains(t, html, "AI rating: ")
	assert.Contains(t, html, ">–<")
	assert.NotContains(t, html, `id="rating-result"`)
	assert.NotContains(t, html, "Full review")
	assert.NotContains(t, html, "Re-rate")
}

func TestUnitOutfitRatingAccordion(t *testing.T) {
	t.Parallel()

	rating := service.OutfitRatingResult{Score: 7, Feedback: "Sharp. Very sharp.", Strengths: []string{"Fit", "Colour"}, Improvements: []string{"Belt"}}
	completed := &service.JobSnapshot{Status: service.JobStatusCompleted}
	tests := []struct {
		name       string
		component  templ.Component
		reviewOpen bool
	}{
		{name: "page load", component: OutfitRatingPanel(OutfitRatingPanelInput{State: service.OutfitRatingState{Attempt: completed, Rating: &rating}})},
		{name: "fresh flag without a finished job", component: OutfitRatingPanel(OutfitRatingPanelInput{Fresh: true, State: service.OutfitRatingState{Attempt: &service.JobSnapshot{Status: service.JobStatusFailed}, Rating: &rating}})},
		{name: "fresh poll result", component: OutfitRatingPanel(OutfitRatingPanelInput{Fresh: true, State: service.OutfitRatingState{Attempt: completed, Rating: &rating}}), reviewOpen: true},
		{name: "sse result", component: OutfitAIRateAppliedEvent(rating), reviewOpen: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			require.NoError(t, tt.component.Render(t.Context(), &out))

			html := out.String()
			assert.Contains(t, html, fmt.Sprintf(`x-data="{ showReview: %t, showStrengths: false, showImprovements: false }"`, tt.reviewOpen))
			for _, s := range []struct {
				id, title, flag string
				open            bool
			}{
				{id: "rating-review", title: "Full review", flag: "showReview", open: tt.reviewOpen},
				{id: "rating-strengths", title: "Strengths (2)", flag: "showStrengths"},
				{id: "rating-improvements", title: "Improvements (1)", flag: "showImprovements"},
			} {
				assert.Contains(t, html, fmt.Sprintf(`<button type="button" aria-controls="%s" aria-expanded="%t" :aria-expanded="%s.toString()" @click="%s = !%s"`, s.id, s.open, s.flag, s.flag, s.flag))
				assert.Contains(t, html, fmt.Sprintf(">%s <span", s.title))
				assert.Contains(t, html, fmt.Sprintf(`<div id="%s" x-show="%s" x-cloak`, s.id, s.flag))
			}
		})
	}
}

func TestUnitFirstSentence(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("word ", 60)
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "empty", text: "", want: ""},
		{name: "single sentence", text: "Solid look.", want: "Solid look."},
		{name: "two sentences", text: "Solid look. Swap the belt.", want: "Solid look."},
		{name: "question and exclamation", text: "Bold choice! It works.", want: "Bold choice!"},
		{name: "no period", text: "Solid look with a navy jacket", want: "Solid look with a navy jacket"},
		{name: "abbreviation e.g.", text: "Add texture, e.g. a knit tie. Then done.", want: "Add texture, e.g. a knit tie."},
		{name: "abbreviation vs.", text: "Navy vs. black is close. Pick navy.", want: "Navy vs. black is close."},
		{name: "decimal", text: "A 7.5 score fits. More later.", want: "A 7.5 score fits."},
		{name: "collapses whitespace", text: "  Solid\n look.  Next.", want: "Solid look."},
		{name: "long sentence truncated at a word", text: long, want: strings.TrimSpace(strings.Repeat("word ", 32)) + "…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, firstSentence(tt.text))
		})
	}
}

func TestUnitManualOutfitRating(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	tests := []struct {
		name         string
		score        *int
		want         []string
		notWant      []string
		wantDisables int
	}{
		{name: "unrated", want: []string{"Your rating: ", ">–<", "Not rated", `aria-label="Rate it yourself"`}, notWant: []string{"hx-delete", "/10<"}, wantDisables: 11},
		{name: "zero", score: new(0), want: []string{`<span class="text-lg font-bold">0</span>`, ">/10<", "hx-delete", `aria-pressed="true"`}, notWant: []string{"Not rated"}, wantDisables: 12},
		{name: "eight", score: new(8), want: []string{`<span class="text-lg font-bold">8</span>`, `hx-vals="{&#34;score&#34;:8}"`, "Clear"}, wantDisables: 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			require.NoError(t, ManualOutfitRating(id, tt.score).Render(t.Context(), &out))

			html := out.String()
			assert.Contains(t, html, `id="manual-outfit-rating"`)
			assert.Contains(t, html, "/outfits/"+id.String()+"/manual-rating")
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assert.NotContains(t, html, `hx-disabled-elt="find button"`, "a button has no descendant button to disable")
			assert.Equal(t, tt.wantDisables, strings.Count(html, `hx-disabled-elt="#manual-outfit-rating button"`))
		})
	}
}

func TestUnitOutfitScoreSticker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		outfit service.Outfit
		want   string
	}{
		{name: "neither"},
		{name: "manual only", outfit: service.Outfit{ManualRating: new(8)}, want: "8/10"},
		{name: "ai only", outfit: service.Outfit{AIRatingScore: new(7)}, want: "AI · 7/10"},
		{name: "both prefers manual", outfit: service.Outfit{ManualRating: new(6), AIRatingScore: new(9)}, want: "6/10"},
		{name: "manual zero beats higher ai", outfit: service.Outfit{ManualRating: new(0), AIRatingScore: new(9)}, want: "0/10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, outfitScoreSticker(tt.outfit))
		})
	}
}
