package handlers_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitOutfitAddItemFromLink(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		url        string
		category   string
		setup      func(m builderAddMocks)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "queues import bound to outfit",
			pathID: outfitID.String(),
			url:    "https://shop.test/p/1",
			setup: func(m builderAddMocks) {
				m.imports.EXPECT().QueueImports(mock.Anything, mock.Anything, service.QueueImportsInput{Links: []string{"https://shop.test/p/1"}, OutfitID: &outfitID}).
					Return([]service.ItemUpload{{ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: "https://shop.test/p/1", Status: service.ItemUploadStatusQueued, OutfitID: &outfitID}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				fmt.Sprintf(`id="builder-pending-%s"`, jobID),
				fmt.Sprintf(`hx-get="/outfits/%s/add-item/%s"`, outfitID, jobID),
				"shop.test",
				"item-uploads-queued",
			},
		},
		{
			name:     "chosen row becomes the category hint",
			pathID:   outfitID.String(),
			url:      "https://shop.test/p/1",
			category: "Shoes",
			setup: func(m builderAddMocks) {
				m.imports.EXPECT().QueueImports(mock.Anything, mock.Anything, service.QueueImportsInput{Links: []string{"https://shop.test/p/1"}, OutfitID: &outfitID, CategoryHint: "Shoes"}).
					Return([]service.ItemUpload{{ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.ItemUploadStatusQueued, OutfitID: &outfitID}}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{name: "unknown category", pathID: outfitID.String(), url: "https://shop.test/p/1", category: "Hats", setup: func(builderAddMocks) {}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Unknown category"}},
		{name: "missing link", pathID: outfitID.String(), setup: func(builderAddMocks) {}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Paste a shop link first"}},
		{name: "not a link", pathID: outfitID.String(), url: "socks", setup: func(builderAddMocks) {}, wantStatus: http.StatusBadRequest},
		{name: "bad outfit id", pathID: "nope", url: "https://shop.test/p/1", setup: func(builderAddMocks) {}, wantStatus: http.StatusBadRequest},
		{
			name:   "unknown outfit",
			pathID: outfitID.String(),
			url:    "https://shop.test/p/1",
			setup: func(m builderAddMocks) {
				m.imports.EXPECT().QueueImports(mock.Anything, mock.Anything, mock.Anything).Return(nil, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "queue failure",
			pathID: outfitID.String(),
			url:    "https://shop.test/p/1",
			setup: func(m builderAddMocks) {
				m.imports.EXPECT().QueueImports(mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupBuilderAddHandler(t)
			tt.setup(m)

			form := url.Values{"url": {tt.url}, "category": {tt.category}}
			req := authedRequest(t, http.MethodPost, "/outfits/x/add-item/link", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()
			handler.AddItemFromLink(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}

func TestUnitOutfitAddItemFromPhoto(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		files      int
		setup      func(m builderAddMocks)
		wantStatus int
		wantInBody []string
	}{
		{
			name:  "queues upload bound to outfit",
			files: 1,
			setup: func(m builderAddMocks) {
				m.uploads.EXPECT().UploadAndAnalyzeMany(mock.Anything, mock.Anything, mock.MatchedBy(func(in service.UploadAndAnalyzeManyInput) bool {
					return len(in.Files) == 1 && in.OutfitID != nil && *in.OutfitID == outfitID
				})).Return(service.UploadAndAnalyzeManyResult{Uploads: []service.ItemUpload{{ID: jobID, SourceFilename: "tee.png", Status: service.ItemUploadStatusQueued}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`id="builder-pending-%s"`, jobID), "tee.png"},
		},
		{name: "no file", setup: func(builderAddMocks) {}, wantStatus: http.StatusBadRequest},
		{name: "two files", files: 2, setup: func(builderAddMocks) {}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Choose one photo"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupBuilderAddHandler(t)
			tt.setup(m)

			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for range tt.files {
				part, err := writer.CreateFormFile("image", "tee.png")
				require.NoError(t, err)
				_, err = part.Write(testPNGBytes)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())

			req := authedRequest(t, http.MethodPost, "/outfits/x/add-item/photo", &body, uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", writer.FormDataContentType())
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()
			handler.AddItemFromPhoto(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}

func TestUnitOutfitShowPendingItem(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	otherOutfit := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		jobPath    string
		upload     service.ItemUpload
		err        error
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:       "still running keeps polling",
			upload:     service.ItemUpload{ID: jobID, Status: service.ItemUploadStatusProcessing, OutfitID: &outfitID, SourceFilename: "tee.png"},
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-trigger="every 2s"`},
		},
		{
			name: "done selects the new item",
			upload: service.ItemUpload{
				ID: jobID, Status: service.ItemUploadStatusCompleted, OutfitID: &outfitID,
				CreatedItem: &service.ItemUploadCreatedItem{ID: itemID, Name: "Linen Shirt", Category: "Tops"},
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`data-id="%s"`, itemID), `data-name="Linen Shirt"`, "addJustAdded($el.dataset)", fmt.Sprintf(`data-review-url="/items/%s/edit?return_to=%%2Foutfits%%2F%s%%2Fedit"`, itemID, outfitID)},
			notInBody:  []string{`hx-trigger="every 2s"`},
		},
		{
			name:       "failed shows message",
			upload:     service.ItemUpload{ID: jobID, Status: service.ItemUploadStatusFailed, OutfitID: &outfitID, ErrorMessage: "Couldn't read that page"},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Couldn&#39;t read that page", `x-init="donePending($el.id)"`, `@click="forgetPending($el.closest('li').id); $el.closest('li').remove()"`},
			notInBody:  []string{`hx-trigger="every 2s"`, `x-init="donePending($el.id); forgetPending`},
		},
		{
			name:       "upload for another outfit is not found",
			upload:     service.ItemUpload{ID: jobID, OutfitID: &otherOutfit},
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "upload without outfit is not found",
			upload:     service.ItemUpload{ID: jobID},
			wantStatus: http.StatusNotFound,
		},
		{name: "missing upload", err: service.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "bad job id", jobPath: "nope", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupBuilderAddHandler(t)
			jobPath := jobID.String()
			if tt.jobPath != "" {
				jobPath = tt.jobPath
			} else {
				m.uploads.EXPECT().GetItemUpload(mock.Anything, mock.Anything, jobID).Return(tt.upload, tt.err)
			}

			req := authedRequest(t, http.MethodGet, "/outfits/x/add-item/y", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			req.SetPathValue("jobID", jobPath)
			w := httptest.NewRecorder()
			handler.ShowPendingItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
			for _, notWant := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), notWant)
			}
		})
	}
}

type builderAddMocks struct {
	imports *mocks.MockBuilderImporter
	uploads *mocks.MockBuilderUploader
}

func setupBuilderAddHandler(t *testing.T) (*handlers.OutfitHandler, builderAddMocks) {
	t.Helper()

	m := builderAddMocks{imports: mocks.NewMockBuilderImporter(t), uploads: mocks.NewMockBuilderUploader(t)}
	handler := handlers.NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), mocks.NewMockOutfitService(t)).
		WithItemSources(handlers.BuilderItemSources{Imports: m.imports, Uploads: m.uploads})
	return handler, m
}
