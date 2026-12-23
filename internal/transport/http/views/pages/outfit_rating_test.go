package pages

import (
	"bytes"
	"strings"
	"testing"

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
		{status: service.JobStatusCompleted, want: "Get an AI rating"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			t.Parallel()
			in := OutfitRatingPanelInput{OutfitID: id, ItemIDs: []uuid.UUID{other}, State: service.OutfitRatingState{
				Attempt: &service.JobSnapshot{Status: tc.status, ErrorMessage: "Could not re-rate"},
				Rating:  &service.OutfitRatingResult{V: 2, Score: 8, Feedback: "Good fit", Strengths: []string{"Nice colours"}, Improvements: []string{"Swap shoes"}, ItemIDs: []uuid.UUID{rated}},
			}}
			var out bytes.Buffer

			require.NoError(t, OutfitRatingPanel(in).Render(t.Context(), &out))

			html := out.String()
			assert.Contains(t, html, tc.want)
			assert.Contains(t, html, "Good fit")
			assert.Contains(t, html, "Nice colours")
			assert.Contains(t, html, "Swap shoes")
			assert.Contains(t, html, "Based on item details only.")
			assert.Contains(t, html, "Rated before your latest changes.")
			if tc.poll {
				assert.Contains(t, html, `hx-trigger="every 2s"`)
			} else {
				assert.NotContains(t, html, `hx-trigger="every 2s"`)
			}

			in.Builder = true
			out.Reset()
			require.NoError(t, OutfitRatingPanel(in).Render(t.Context(), &out))
			html = out.String()
			assert.NotContains(t, html, " else")
			if tc.poll {
				assert.Contains(t, html, `<button type="button" disabled`)
				assert.NotContains(t, html, `:disabled=`)
			} else {
				assert.Contains(t, html, `:disabled="selectedItems.length === 0"`)
			}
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
		{name: "unrated", want: []string{"Not rated", "Rate it yourself"}, notWant: []string{"hx-delete"}, wantDisables: 11},
		{name: "zero", score: new(0), want: []string{">0/10<", "hx-delete", `aria-pressed="true"`}, wantDisables: 12},
		{name: "eight", score: new(8), want: []string{">8/10<", `hx-vals="{&#34;score&#34;:8}"`, "Clear"}, wantDisables: 12},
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
