package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitProductImportBatch(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	upload := service.ItemUpload{
		ID: uuid.Must(uuid.NewV7()), Kind: service.ItemImportLinkJobKind, SourceURL: "https://www.mr-marvis.com/p/1",
		Status: service.ItemUploadStatusQueued, Stage: service.ImportStageQueued,
	}

	tests := []struct {
		name       string
		urls       string
		setup      func(*mocks.MockProductImportService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "queues the links",
			urls: "https://www.mr-marvis.com/p/1\n https://shop.example/p/2 ",
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().QueueImports(mock.Anything, userID, service.QueueImportsInput{
					Links: []string{"https://www.mr-marvis.com/p/1", "https://shop.example/p/2"},
				}).Return([]service.ItemUpload{upload}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="item-upload-queue-panel"`, `hx-swap-oob`, "Importing in the background", "www.mr-marvis.com", `id="link-imports-queued"`, "1 link queued."},
		},
		{
			name: "no links",
			urls: " ",
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().QueueImports(mock.Anything, userID, mock.Anything).Return(nil, service.ErrNoLinks)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add a shop link first"},
		},
		{
			name: "too many links",
			urls: "a b",
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().QueueImports(mock.Anything, userID, mock.Anything).Return(nil, service.ErrTooManyLinks)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add up to 10 links at a time"},
		},
		{
			name: "service failure",
			urls: "a",
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().QueueImports(mock.Anything, userID, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Couldn&#39;t start those imports"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockProductImportService(t)
			tt.setup(svc)
			handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/items/from-link/batch", strings.NewReader(url.Values{"urls": {tt.urls}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			handler.Batch(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitProductImportRetry(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	upload := service.ItemUpload{ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: "https://shop.example/p/1", Status: service.ItemUploadStatusQueued}

	tests := []struct {
		name       string
		id         string
		form       url.Values
		setup      func(*mocks.MockProductImportService)
		wantStatus int
		wantInBody []string
	}{
		{name: "bad id", id: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid import ID"}},
		{
			name: "retries with pasted html",
			id:   jobID.String(),
			form: url.Values{"page_html": {"<html></html>"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().RetryImport(mock.Anything, userID, service.RetryImportInput{JobID: jobID, PageHTML: "<html></html>"}).Return(upload, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="item-upload-queue-panel"`, "hx-swap-oob", `hx-trigger="load, every 2s"`},
		},
		{
			name: "not retryable",
			id:   jobID.String(),
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().RetryImport(mock.Anything, userID, mock.Anything).Return(service.ItemUpload{}, service.ErrImportNotRetryable)
			},
			wantStatus: http.StatusConflict,
			wantInBody: []string{"That import can&#39;t be retried"},
		},
		{
			name:       "page source too large",
			id:         jobID.String(),
			form:       url.Values{"page_html": {strings.Repeat("a", 3<<20)}},
			wantStatus: http.StatusRequestEntityTooLarge,
			wantInBody: []string{"That page source is too large"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockProductImportService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/items/imports/x/retry", strings.NewReader(tt.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("jobID", tt.id)
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			handler.Retry(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitProductImportHandler_ShowFromLink(t *testing.T) {
	t.Parallel()

	svc := mocks.NewMockProductImportService(t)
	svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return([]string{"Bamboo"}, nil)
	handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
	w := httptest.NewRecorder()
	handler.ShowFromLink(w, httptest.NewRequest(http.MethodGet, "/items/from-link", nil))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Add from links")
	assert.Contains(t, w.Body.String(), `<option value="Bamboo">`)
}
