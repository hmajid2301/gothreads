package components

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitRatingActivityDock(t *testing.T) {
	t.Parallel()
	id := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		status, label, suffix, linkID string
		draft, poll                   bool
	}{
		{status: service.JobStatusQueued, label: "Rating queued", suffix: "/edit", linkID: "rating-open-%s-draft", draft: true, poll: true},
		{status: service.JobStatusProcessing, label: "Rating…", linkID: "rating-open-%s", poll: true},
		{status: service.JobStatusCompleted, label: "Rating ready", linkID: "rating-open-%s"},
		{status: service.JobStatusFailed, label: "Rating failed", linkID: "rating-open-%s"},
		{status: service.JobStatusCancelled, label: "Cancelled", linkID: "rating-open-%s"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC)
			var out bytes.Buffer
			upload := service.ItemUpload{SourceFilename: "shirt.jpg", Status: service.ItemUploadStatusCompleted, UpdatedAt: now}
			activity := service.OutfitRatingActivity{OutfitID: id, Name: "Weekend layers", IsDraft: tc.draft, Status: tc.status, UpdatedAt: now}

			require.NoError(t, BackgroundActivityDock([]service.ItemUpload{upload}, []service.OutfitRatingActivity{activity}).Render(t.Context(), &out))

			html := out.String()
			assert.Contains(t, html, "1 item ready")
			assert.Contains(t, html, "shirt.jpg")
			assert.Contains(t, html, "Weekend layers")
			assert.Contains(t, html, tc.label)
			if tc.status == service.JobStatusCancelled {
				assert.NotContains(t, html, "failed")
			}
			assert.Contains(t, html, fmt.Sprintf(`href="/outfits/%s%s"`, id, tc.suffix))
			assert.Contains(t, html, fmt.Sprintf(`id="`+tc.linkID+`" hx-preserve`, id), "the 2s poll must not replace the link mid-click")
			assert.Equal(t, tc.poll, bytes.Contains(out.Bytes(), []byte("every 2s")))
		})
	}
}
