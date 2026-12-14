package components_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitItemUploadDock(t *testing.T) {
	t.Parallel()

	now := time.Now()
	itemID := uuid.Must(uuid.NewV7())
	upload := func(status service.ItemUploadStatus, age time.Duration) service.ItemUpload {
		return service.ItemUpload{ID: uuid.Must(uuid.NewV7()), SourceFilename: "shirt.jpg", Status: status, UpdatedAt: now.Add(-age)}
	}
	done := upload(service.ItemUploadStatusCompleted, time.Minute)
	done.CreatedItem = &service.ItemUploadCreatedItem{ID: itemID, Name: "Oxford Shirt", ImageURL: "/images/oxford.png"}

	tests := []struct {
		name    string
		uploads []service.ItemUpload
		want    []string
		missing []string
	}{
		{
			name:    "no uploads renders an empty placeholder",
			want:    []string{`id="item-upload-queue-panel"`},
			missing: []string{"Uploads ·"},
		},
		{
			name:    "active uploads poll and show progress",
			uploads: []service.ItemUpload{upload(service.ItemUploadStatusProcessing, 0), upload(service.ItemUploadStatusQueued, 0), done},
			want:    []string{"Uploads · processing 2 of 3", `hx-trigger="every 2s"`, `aria-valuenow="1"`, "Removing background and tagging"},
			missing: []string{"Clear finished uploads"},
		},
		{
			name:    "finished uploads stop polling and offer review and clear",
			uploads: []service.ItemUpload{done},
			want:    []string{"Uploads · 1 item ready", "Oxford Shirt", `href="/items/` + itemID.String() + `/edit"`, "Review", `src="/images/oxford.png?w=480"`, "Clear finished uploads"},
			missing: []string{"every 2s"},
		},
		{
			name:    "failures are counted",
			uploads: []service.ItemUpload{done, upload(service.ItemUploadStatusFailed, time.Minute)},
			want:    []string{"1 done, 1 failed"},
		},
		{
			name:    "old finished uploads are hidden",
			uploads: []service.ItemUpload{upload(service.ItemUploadStatusCompleted, 48*time.Hour)},
			missing: []string{"Uploads ·"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemUploadQueuePanel(tt.uploads).Render(t.Context(), &buf))
			html := buf.String()
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, m := range tt.missing {
				assert.NotContains(t, html, m)
			}
		})
	}
}

func TestUnitUploadDock(t *testing.T) {
	t.Parallel()

	now := time.Now()
	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	link := func(status service.ItemUploadStatus, stage service.ImportStage) service.ItemUpload {
		return service.ItemUpload{
			ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: "https://www.mr-marvis.com/p/1",
			Status: status, Stage: stage, UpdatedAt: now,
		}
	}
	done := link(service.ItemUploadStatusCompleted, service.ImportStageDone)
	done.CreatedItem = &service.ItemUploadCreatedItem{ID: itemID, Name: "Navy Chinos"}
	failed := link(service.ItemUploadStatusFailed, service.ImportStageFetching)
	failed.ErrorMessage = "Couldn't read that page"
	retried := failed
	retried.RetriedAs = true

	tests := []struct {
		name    string
		uploads []service.ItemUpload
		want    []string
		missing []string
	}{
		{
			name:    "active link row shows host and stage",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusProcessing, service.ImportStageFetching)},
			want:    []string{"Adding items · processing 1 of 1", "www.mr-marvis.com", "Fetching page", `hx-trigger="every 2s"`},
			missing: []string{"Retry"},
		},
		{
			name:    "reading stage",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusProcessing, service.ImportStageReading)},
			want:    []string{"Reading details"},
		},
		{
			name:    "saving photo stage",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusProcessing, service.ImportStageSavingPhoto)},
			want:    []string{"Saving photo"},
		},
		{
			name:    "done row offers review and draft chip",
			uploads: []service.ItemUpload{done},
			want:    []string{"Navy Chinos", "Done", `href="/items/` + itemID.String() + `/edit"`, "Review", "Draft"},
			missing: []string{"every 2s"},
		},
		{
			name:    "failed row offers retry and paste",
			uploads: []service.ItemUpload{failed},
			want: []string{
				"Couldn&#39;t read that page", "Retry", `hx-post="/items/imports/` + jobID.String() + `/retry"`,
				"Paste page source", `x-show="paste"`, "x-cloak", `name="page_html"`,
			},
		},
		{
			name:    "retried failure hides retry",
			uploads: []service.ItemUpload{retried},
			want:    []string{"Couldn&#39;t read that page"},
			missing: []string{"Retry", "Paste page source"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemUploadQueuePanel(tt.uploads).Render(t.Context(), &buf))
			html := buf.String()
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, m := range tt.missing {
				assert.NotContains(t, html, m)
			}
		})
	}
}
