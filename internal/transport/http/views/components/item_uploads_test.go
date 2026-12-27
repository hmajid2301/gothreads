package components_test

import (
	"bytes"
	"fmt"
	"strings"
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
			want:    []string{"Uploads · processing 2 of 3", `hx-trigger="every 2s, outfit-rating-started from:body"`, `aria-valuenow="1"`, "Removing background and tagging"},
			missing: []string{"Clear finished uploads"},
		},
		{
			name:    "finished uploads stop polling and offer review and clear",
			uploads: []service.ItemUpload{done},
			want:    []string{"Uploads · 1 item ready", "Oxford Shirt", `href="/items/` + itemID.String() + `/edit?source=ai"`, "Review", `src="/images/oxford.png?w=480"`, "Clear finished uploads"},
			missing: []string{"every 2s"},
		},
		{
			name:    "failures are counted",
			uploads: []service.ItemUpload{done, upload(service.ItemUploadStatusFailed, time.Minute)},
			want:    []string{"1 done, 1 failed"},
		},
		{
			name:    "retrying uploads keep polling without a failure or retry",
			uploads: []service.ItemUpload{upload(service.ItemUploadStatusRetrying, 0)},
			want:    []string{"Uploads · processing 1 of 1", "Retrying…", `hx-trigger="every 2s, outfit-rating-started from:body"`},
			missing: []string{"failed", ">Retry</button>", "text-error"},
		},
		{
			name:    "stale processing shows delayed instead of failed",
			uploads: []service.ItemUpload{upload(service.ItemUploadStatusProcessing, 11*time.Minute)},
			want:    []string{"Taking longer than usual", `hx-trigger="every 2s, outfit-rating-started from:body"`},
			missing: []string{"failed", ">Retry</button>", "Removing background"},
		},
		{
			name:    "recent processing is not delayed",
			uploads: []service.ItemUpload{upload(service.ItemUploadStatusProcessing, 9*time.Minute)},
			want:    []string{"Removing background and tagging"},
			missing: []string{"Taking longer than usual"},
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
	blocked := failed
	blocked.FailReason = service.ImportFailBlocked
	missing := failed
	missing.FailReason = service.ImportFailNotFound
	pasted := link(service.ItemUploadStatusProcessing, service.ImportStageFetching)
	pasted.Pasted = true
	noPhoto := done
	noPhoto.PhotoMissing = true

	tests := []struct {
		name    string
		uploads []service.ItemUpload
		want    []string
		missing []string
	}{
		{
			name:    "active link row shows host and stage",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusProcessing, service.ImportStageFetching)},
			want:    []string{"Adding items · processing 1 of 1", "www.mr-marvis.com · 1", "Fetching page", `hx-trigger="every 2s, outfit-rating-started from:body"`},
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
			want:    []string{"Navy Chinos", "Done", `href="/items/` + itemID.String() + `/edit?source=ai"`, "Review", "Draft"},
			missing: []string{"every 2s"},
		},
		{
			name:    "failed row offers retry and paste",
			uploads: []service.ItemUpload{failed},
			want: []string{
				"Couldn&#39;t read that page", `font-semibold bg-primary text-ink">Retry</button>`, `hx-post="/items/imports/` + jobID.String() + `/retry"`,
				"Paste page source", `x-show="paste"`, "x-cloak", `name="page_html"`,
			},
		},
		{
			name:    "queued row says it is waiting",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusQueued, service.ImportStageQueued)},
			want:    []string{"Waiting in queue…"},
			missing: []string{"Fetching page"},
		},
		{
			name:    "pasted retry is not fetched",
			uploads: []service.ItemUpload{pasted},
			want:    []string{"Reading pasted page…"},
			missing: []string{"Fetching page"},
		},
		{
			name:    "reading stage mentions AI",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusProcessing, service.ImportStageReading)},
			want:    []string{"Reading details with AI"},
		},
		{
			name:    "missing photo is called out",
			uploads: []service.ItemUpload{noPhoto},
			want:    []string{"Added without a photo"},
		},
		{
			name:    "paste form explains each step and guards size",
			uploads: []service.ItemUpload{failed},
			want: []string{
				`href="https://www.mr-marvis.com/p/1"`, "Open the product page", "Ctrl+U", "Ctrl+A",
				"Needs a desktop browser", "max: 2097152", "MB of 2 MB", "doesn't look like page source",
				`:disabled="size === 0 || size > max"`,
			},
		},
		{
			name:    "blocked shop leads with paste",
			uploads: []service.ItemUpload{blocked},
			want:    []string{`font-semibold bg-primary text-ink">Paste page source</button>`, `font-semibold bg-card text-foreground">Retry</button>`},
		},
		{
			name:    "missing page does not push retry",
			uploads: []service.ItemUpload{missing},
			want:    []string{`font-semibold bg-card text-foreground">Retry</button>`, `font-semibold bg-card text-foreground">Paste page source</button>`},
			missing: []string{"bg-primary text-ink\">Retry"},
		},
		{
			name:    "long errors wrap instead of truncating",
			uploads: []service.ItemUpload{blocked},
			want:    []string{`class="text-error line-clamp-2 text-xs"`},
		},
		{
			name: "needs help leads with paste and is counted",
			uploads: []service.ItemUpload{func() service.ItemUpload {
				u := link(service.ItemUploadStatusNeedsHelp, service.ImportStageFetching)
				u.ErrorMessage = "This shop blocks automatic reading. Paste the page source instead."
				return u
			}()},
			want: []string{
				"0 done, 1 need your help", "This shop blocks automatic reading",
				`font-semibold bg-primary text-ink">Paste page source</button>`, "✋",
			},
			missing: []string{"failed", `hx-trigger="every 2s"`},
		},
		{
			name:    "retrying link shows retrying instead of its stage",
			uploads: []service.ItemUpload{link(service.ItemUploadStatusRetrying, service.ImportStageFetching)},
			want:    []string{"Retrying…"},
			missing: []string{"Fetching page", ">Retry</button>", "Paste page source"},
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

func TestUnitUploadDockPhotoRetry(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	photo := func(status service.ItemUploadStatus) service.ItemUpload {
		return service.ItemUpload{
			ID: jobID, Kind: service.ItemAnalyzeUploadJobKind, SourceFilename: "linen-shirt.jpg",
			Status: status, ErrorMessage: "AI couldn't tag this photo.", UpdatedAt: time.Now(),
		}
	}
	kept := photo(service.ItemUploadStatusFailed)
	kept.PhotoRetryable = true
	gone := photo(service.ItemUploadStatusFailed)
	retried := kept
	retried.RetriedAs = true
	flagged := kept
	flagged.NeedsOperator = true
	retryURL := fmt.Sprintf(`hx-post="/items/uploads/%s/retry"`, jobID)
	againURL := fmt.Sprintf(`hx-post="/items/uploads/%s/photo"`, jobID)

	tests := []struct {
		name    string
		upload  service.ItemUpload
		want    []string
		missing []string
	}{
		{name: "kept photo offers retry", upload: kept, want: []string{retryURL, ">Retry</button>"}, missing: []string{againURL, "Upload the photo again"}},
		{name: "expired photo asks for a new upload", upload: gone, want: []string{againURL, "Upload the photo again", `type="file"`}, missing: []string{retryURL}},
		{name: "retried upload offers nothing", upload: retried, missing: []string{retryURL, againURL}},
		{name: "operator flagged upload offers nothing", upload: flagged, missing: []string{retryURL, againURL}},
		{name: "running upload offers nothing", upload: func() service.ItemUpload { u := kept; u.Status = service.ItemUploadStatusRetrying; return u }(), missing: []string{retryURL, againURL}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemUploadQueuePanel([]service.ItemUpload{tt.upload}).Render(t.Context(), &buf))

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

func TestUnitUploadDockItemPhotos(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photo := func(name string, status service.ItemUploadStatus) service.ItemUpload {
		return service.ItemUpload{
			ID: uuid.Must(uuid.NewV7()), Kind: service.ItemPhotoJobKind, SourceFilename: name, Status: status, UpdatedAt: time.Now(),
			Photo: &service.ItemUploadPhoto{ItemID: itemID, ItemName: "Navy Oxford Shirt"},
		}
	}
	kept := photo("label.jpg", service.ItemUploadStatusProcessing)
	kept.Photo.KeepBackground = true
	done := photo("back.jpg", service.ItemUploadStatusCompleted)
	done.Photo.PhotoURL = "/images/items/u/photos/i/back.png"
	keptDone := done
	keptDone.Photo = &service.ItemUploadPhoto{ItemID: itemID, ItemName: "Navy Oxford Shirt", KeepBackground: true, PhotoURL: done.Photo.PhotoURL}
	failed := photo("blurry.jpg", service.ItemUploadStatusFailed)
	failed.ErrorMessage = "Couldn't read that photo. Try a JPG, PNG or WebP."
	failed.PhotoRetryable = true
	itemURL := fmt.Sprintf(`href="/items/%s"`, itemID)
	full := photo("ninth.jpg", service.ItemUploadStatusFailed)
	full.ErrorMessage = "This item already has the maximum number of photos."
	full.PhotoRetryable = true
	full.FailReason = service.ItemPhotoFailLimit
	gone := photo("orphan.jpg", service.ItemUploadStatusFailed)
	gone.ErrorMessage = "This item was deleted."
	gone.PhotoRetryable = true
	gone.FailReason = service.ItemPhotoFailItemDeleted

	tests := []struct {
		name    string
		uploads []service.ItemUpload
		want    []string
		missing []string
	}{
		{
			name:    "each photo shows its own state",
			uploads: []service.ItemUpload{photo("front.jpg", service.ItemUploadStatusPending), photo("side.jpg", service.ItemUploadStatusQueued), photo("back.jpg", service.ItemUploadStatusProcessing), kept},
			want:    []string{"Photos · processing 4 of 4", "front.jpg", "Uploading…", "side.jpg", "Waiting in queue…", "Removing background…", "label.jpg", "Saving photo…"},
			missing: []string{"tagging", "Review"},
		},
		{
			name:    "finished photo links to the item and shows the new photo",
			uploads: []service.ItemUpload{done},
			want:    []string{"Photos · 1 photo added", "Added to Navy Oxford Shirt", itemURL, `aria-label="Open Navy Oxford Shirt"`, ">Open</a>", `src="/images/items/u/photos/i/back.png?w=480"`},
			missing: []string{"Review", "Added to wardrobe", "background kept", fmt.Sprintf(`/items/%s/edit`, itemID)},
		},
		{
			name:    "kept background is called out",
			uploads: []service.ItemUpload{keptDone, done},
			want:    []string{"Photos · 2 photos added", "Added to Navy Oxford Shirt, background kept"},
		},
		{
			name:    "failed photo shows the reason and a retry",
			uploads: []service.ItemUpload{failed, done},
			want:    []string{"1 done, 1 failed", "Couldn&#39;t read that photo", fmt.Sprintf(`hx-post="/items/uploads/%s/retry"`, failed.ID), ">Retry</button>"},
		},
		{
			name:    "a photo over the limit offers the item instead of a retry that would fail again",
			uploads: []service.ItemUpload{full},
			want:    []string{"maximum number of photos", itemURL, `aria-label="Open Navy Oxford Shirt"`},
			missing: []string{"/retry", "Re-upload"},
		},
		{
			name:    "a photo for a deleted item offers nothing",
			uploads: []service.ItemUpload{gone},
			want:    []string{"This item was deleted."},
			missing: []string{"/retry", "Re-upload", itemURL},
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

func TestUnitUploadDockOOBRefreshes(t *testing.T) {
	t.Parallel()

	upload := service.ItemUpload{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemImportLinkJobKind, SourceURL: "https://shop.example/p", UpdatedAt: time.Now()}
	tests := []struct {
		name    string
		status  service.ItemUploadStatus
		trigger string
	}{
		{name: "active", status: service.ItemUploadStatusQueued, trigger: `hx-trigger="load, every 2s"`},
		{name: "finished", status: service.ItemUploadStatusFailed, trigger: `hx-trigger="load"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			u := upload
			u.Status = tt.status
			var buf bytes.Buffer
			require.NoError(t, components.ItemUploadQueuePanelOOB([]service.ItemUpload{u}).Render(t.Context(), &buf))
			assert.Contains(t, buf.String(), tt.trigger)
			assert.Contains(t, buf.String(), `hx-get="/items/uploads"`)
		})
	}
}

func TestUnitItemUploadQueueCard(t *testing.T) {
	t.Parallel()

	now := time.Now()
	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	done := service.ItemUpload{
		ID: uuid.Must(uuid.NewV7()), SourceFilename: "shirt.jpg",
		Status: service.ItemUploadStatusCompleted, UpdatedAt: now,
	}
	done.CreatedItem = &service.ItemUploadCreatedItem{ID: itemID, Name: "Oxford Shirt", ImageURL: "/images/oxford.png"}

	failed := service.ItemUpload{
		ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: "https://www.mr-marvis.com/p/1",
		Status: service.ItemUploadStatusFailed, Stage: service.ImportStageFetching, UpdatedAt: now,
	}
	failed.ErrorMessage = "Couldn't read that page"

	queued := service.ItemUpload{
		ID: uuid.Must(uuid.NewV7()), SourceFilename: "shirt.jpg",
		Status: service.ItemUploadStatusQueued, UpdatedAt: now,
	}

	tests := []struct {
		name        string
		uploads     []service.ItemUpload
		want        []string
		missing     []string
		wantTrigger string
	}{
		{
			name:    "completed upload shows item name and review link",
			uploads: []service.ItemUpload{done},
			want: []string{
				`id="item-upload-queue-card"`, "Uploads · 1 item ready", "Oxford Shirt",
				`href="/items/` + itemID.String() + `/edit?source=ai"`, "Review",
			},
			missing: []string{"Nothing added yet"},
		},
		{
			name:    "failed link import offers retry",
			uploads: []service.ItemUpload{failed},
			want: []string{
				`id="item-upload-queue-card"`, "Retry",
				`hx-post="/items/imports/` + jobID.String() + `/retry"`,
			},
			missing: []string{"Nothing added yet"},
		},
		{
			name:        "active upload polls the queue",
			uploads:     []service.ItemUpload{queued},
			want:        []string{`id="item-upload-queue-card"`, "shirt.jpg"},
			missing:     []string{"Nothing added yet"},
			wantTrigger: `hx-trigger="every 2s"`,
		},
		{
			name:    "nil uploads render an empty-state hint",
			uploads: nil,
			want:    []string{`id="item-upload-queue-card"`, "Nothing added yet"},
			missing: []string{"aria-label=\"Upload progress\""},
		},
		{
			name:    "empty uploads render an empty-state hint",
			uploads: []service.ItemUpload{},
			want:    []string{`id="item-upload-queue-card"`, "Nothing added yet"},
			missing: []string{"aria-label=\"Upload progress\""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemUploadQueueCard(tt.uploads).Render(t.Context(), &buf))
			html := buf.String()
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, m := range tt.missing {
				assert.NotContains(t, html, m)
			}
			assert.NotContains(t, html, "fixed")

			sectionStart := strings.Index(html, "<section")
			require.GreaterOrEqual(t, sectionStart, 0)
			sectionEnd := strings.Index(html[sectionStart:], ">")
			require.Greater(t, sectionEnd, 0)
			rootTag := html[sectionStart : sectionStart+sectionEnd+1]
			assert.Contains(t, rootTag, `id="item-upload-queue-card"`)
			if tt.wantTrigger == "" {
				assert.NotContains(t, rootTag, "hx-get")
				assert.NotContains(t, rootTag, "hx-trigger")
				assert.NotContains(t, rootTag, `hx-swap="`)
				return
			}
			assert.Contains(t, rootTag, `hx-get="/items/new/queue"`)
			assert.Contains(t, rootTag, tt.wantTrigger)
			assert.Contains(t, rootTag, `hx-swap="outerHTML"`)
		})
	}
}

func TestUnitItemUploadQueueCardOOB(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		uploads     []service.ItemUpload
		wantTrigger string
	}{
		{name: "nil uploads still render the card", uploads: nil},
		{
			name: "active upload renders the card and polls on load and every 2s",
			uploads: []service.ItemUpload{{
				ID: uuid.Must(uuid.NewV7()), SourceFilename: "shirt.jpg",
				Status: service.ItemUploadStatusQueued, UpdatedAt: time.Now(),
			}},
			wantTrigger: `hx-trigger="load, every 2s"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemUploadQueueCardOOB(tt.uploads).Render(t.Context(), &buf))
			html := buf.String()
			sectionStart := strings.Index(html, "<section")
			require.GreaterOrEqual(t, sectionStart, 0)
			sectionEnd := strings.Index(html[sectionStart:], ">")
			require.Greater(t, sectionEnd, 0)
			rootTag := html[sectionStart : sectionStart+sectionEnd+1]
			assert.Contains(t, rootTag, `id="item-upload-queue-card"`)
			assert.Contains(t, rootTag, `hx-swap-oob="outerHTML"`)
			if tt.wantTrigger == "" {
				assert.NotContains(t, rootTag, "hx-get")
				assert.NotContains(t, rootTag, "hx-trigger")
				assert.NotContains(t, rootTag, `hx-swap="`)
				return
			}
			assert.Contains(t, rootTag, `hx-get="/items/new/queue"`)
			assert.Contains(t, rootTag, tt.wantTrigger)
			assert.Contains(t, rootTag, `hx-swap="outerHTML"`)
		})
	}
}
