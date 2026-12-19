package pages

import (
	"bytes"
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
		{status: service.JobStatusCompleted, want: "Rate This Outfit"},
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
