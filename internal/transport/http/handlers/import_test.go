package handlers_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitImportHandler_WriteLock(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		path       string
		htmx       bool
		running    *bool
		runningErr error
		wantStatus int
		wantBody   string
	}{
		{name: "GET passes without a check", method: http.MethodGet, path: "/wardrobe", wantStatus: http.StatusOK},
		{name: "POST passes when nothing runs", method: http.MethodPost, path: "/items", running: new(false), wantStatus: http.StatusOK},
		{name: "POST is locked during an import", method: http.MethodPost, path: "/items", running: new(true), wantStatus: http.StatusLocked, wantBody: "Import in progress"},
		{name: "HTMX gets a toast", method: http.MethodPut, path: "/settings/location", htmx: true, running: new(true), wantStatus: http.StatusLocked, wantBody: `hx-swap-oob`},
		{name: "a failed lock check blocks the write", method: http.MethodPost, path: "/items", running: new(false), runningErr: assert.AnError, wantStatus: http.StatusServiceUnavailable, wantBody: "Try again"},
		{name: "import routes are exempt", method: http.MethodPost, path: "/settings/import/abc/confirm", wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := mocks.NewMockAccountImporter(t)
			if tt.running != nil {
				imports.EXPECT().Running(mock.Anything).Return(*tt.running, tt.runningErr)
			}
			h := newImportHandler(imports)
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
			req := authedRequest(t, tt.method, tt.path, nil, uuid.Must(uuid.NewV7()))
			if tt.htmx {
				req.Header.Set("HX-Request", "true")
			}
			w := httptest.NewRecorder()

			h.WriteLock(next).ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
		})
	}
}

func TestUnitImportHandler_Upload(t *testing.T) {
	t.Parallel()

	staged := service.Import{ID: uuid.Must(uuid.NewV7()), Status: service.ImportUploaded, ZipKey: "imports/x.zip", Summary: service.ImportSummary{Version: 4, Counts: service.ImportCounts{Items: 12}}}
	rejected := service.Import{ID: uuid.Must(uuid.NewV7()), Status: service.ImportUploaded, Summary: service.ImportSummary{Errors: []string{"The file isn't a gothreads export ZIP."}}}

	tests := []struct {
		name       string
		field      string
		data       []byte
		staged     *service.Import
		wantStatus int
		wantBody   []string
		notBody    []string
	}{
		{name: "valid zip shows the summary and the replace form", field: "file", data: []byte("PK zip"), staged: &staged, wantStatus: http.StatusOK, wantBody: []string{"Ready to import", ">12<", "Replace my wardrobe", "Type <span class=\"font-semibold\">REPLACE</span>"}},
		{name: "not a zip shows the errors and no replace form", field: "file", data: []byte("hello"), staged: &rejected, wantStatus: http.StatusOK, wantBody: []string{"can't be imported", "isn&#39;t a gothreads export ZIP"}, notBody: []string{"Replace my wardrobe"}},
		{name: "too big", field: "file", data: bytes.Repeat([]byte("x"), 2048), wantStatus: http.StatusRequestEntityTooLarge, wantBody: []string{"larger than"}},
		{name: "no file", field: "other", data: []byte("x"), wantStatus: http.StatusBadRequest, wantBody: []string{"Choose an export ZIP"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := mocks.NewMockAccountImporter(t)
			if tt.staged != nil {
				imports.EXPECT().Stage(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, f *os.File) (service.Import, error) {
					got, err := io.ReadAll(f)
					require.NoError(t, err)
					assert.Equal(t, tt.data, got, "the upload is streamed to a temp file")
					return *tt.staged, nil
				})
			}
			h := handlers.NewImportHandler(handlers.NewImportHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Imports: imports, Validate: httptransport.NewRequestValidator(), MaxBytes: 1024,
			})
			body, contentType := multipartBody(t, tt.field, tt.data)
			req := authedRequest(t, http.MethodPost, "/settings/import", body, uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()

			h.Upload(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitImportHandler_Confirm(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		body         string
		confirmErr   error
		callConfirm  bool
		wantStatus   int
		wantRedirect string
		wantBody     string
		wantRetarget string
	}{
		{name: "REPLACE starts the import", body: `{"confirm":"REPLACE"}`, callConfirm: true, wantStatus: http.StatusNoContent, wantRedirect: fmt.Sprintf("/settings/import/%s", id)},
		{name: "anything else is a form error", body: `{"confirm":"replace"}`, wantStatus: http.StatusBadRequest, wantBody: "Type REPLACE to confirm.", wantRetarget: "#import-confirm-errors"},
		{name: "missing confirm is a form error", body: `{}`, wantStatus: http.StatusBadRequest, wantBody: "Type REPLACE to confirm.", wantRetarget: "#import-confirm-errors"},
		{name: "bad json", body: `{`, wantStatus: http.StatusBadRequest, wantBody: "Invalid request"},
		{name: "another import running", body: `{"confirm":"REPLACE"}`, callConfirm: true, confirmErr: service.ErrImportRunning, wantStatus: http.StatusConflict, wantBody: "already running"},
		{name: "not ready", body: `{"confirm":"REPLACE"}`, callConfirm: true, confirmErr: service.ErrImportNotReady, wantStatus: http.StatusConflict, wantBody: "can&#39;t be started"},
		{name: "unknown import", body: `{"confirm":"REPLACE"}`, callConfirm: true, confirmErr: service.ErrNotFound, wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := mocks.NewMockAccountImporter(t)
			if tt.callConfirm {
				imports.EXPECT().Confirm(mock.Anything, id).Return(tt.confirmErr)
			}
			req := authedRequest(t, http.MethodPost, "/settings/import/x/confirm", strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", id.String())
			w := httptest.NewRecorder()

			newImportHandler(imports).Confirm(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tt.wantBody)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
		})
	}
}

func TestUnitImportHandler_Show(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		imp          service.Import
		getErr       error
		htmx         bool
		wantStatus   int
		wantBody     []string
		wantRedirect string
		wantFlash    bool
	}{
		{name: "uploaded shows the summary", imp: service.Import{ID: id, Status: service.ImportUploaded, ZipKey: "k", Summary: service.ImportSummary{Version: 3, NotInExport: []string{"Repairs"}}}, wantStatus: http.StatusOK, wantBody: []string{"Not in this export", "Repairs", "Replace my wardrobe"}},
		{name: "running shows progress over SSE", imp: service.Import{ID: id, Status: service.ImportRunning, Stage: service.ImportStepPhotos}, wantStatus: http.StatusOK, wantBody: []string{fmt.Sprintf(`sse-connect="/settings/import/%s/events"`, id), "Uploading photos", `data-state="active"`, "/static/img/gopher/happy.svg"}},
		{name: "failed says nothing changed", imp: service.Import{ID: id, Status: service.ImportFailed, Error: "The import failed and nothing was changed."}, wantStatus: http.StatusOK, wantBody: []string{"Import failed", "Nothing was changed."}},
		{name: "done redirects to settings with a flash", imp: service.Import{ID: id, Status: service.ImportDone}, wantStatus: http.StatusSeeOther, wantFlash: true},
		{name: "done over htmx uses HX-Redirect", imp: service.Import{ID: id, Status: service.ImportDone}, htmx: true, wantStatus: http.StatusNoContent, wantRedirect: "/settings#data", wantFlash: true},
		{name: "unknown import", getErr: service.ErrNotFound, wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := mocks.NewMockAccountImporter(t)
			imports.EXPECT().Get(mock.Anything, id).Return(tt.imp, tt.getErr)
			req := authedRequest(t, http.MethodGet, "/settings/import/x", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", id.String())
			if tt.htmx {
				req.Header.Set("HX-Request", "true")
			}
			w := httptest.NewRecorder()

			newImportHandler(imports).Show(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantBody {
				assert.Contains(t, w.Body.String(), s)
			}
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Equal(t, tt.wantFlash, strings.Contains(w.Header().Get("Set-Cookie"), flash.CookieName))
		})
	}
}

func TestUnitImportHandler_Backup(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	created := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		openErr    error
		wantStatus int
		wantBody   string
	}{
		{name: "streams the backup", wantStatus: http.StatusOK, wantBody: "zip-bytes"},
		{name: "expired backup", openErr: service.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "storage error", openErr: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := mocks.NewMockAccountImporter(t)
			var body io.ReadCloser
			if tt.openErr == nil {
				body = io.NopCloser(strings.NewReader("zip-bytes"))
			}
			imports.EXPECT().OpenBackup(mock.Anything, id).Return(body, service.Import{ID: id, CreatedAt: created}, tt.openErr)
			req := authedRequest(t, http.MethodGet, "/settings/import/x/backup", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", id.String())
			w := httptest.NewRecorder()

			newImportHandler(imports).Backup(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
			if tt.openErr == nil {
				assert.Equal(t, "application/zip", w.Header().Get("Content-Type"))
				assert.Contains(t, w.Header().Get("Content-Disposition"), "gothreads-backup-2026-12-25.zip")
			}
		})
	}
}

func TestUnitImportHandler_Restore(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		restored   service.Import
		restoreErr error
		wantStatus int
		wantBody   string
	}{
		{name: "stages the backup and shows its summary", restored: service.Import{ID: uuid.Must(uuid.NewV7()), Status: service.ImportUploaded, ZipKey: "k", Summary: service.ImportSummary{Version: 4}}, wantStatus: http.StatusOK, wantBody: "Replace my wardrobe"},
		{name: "expired backup", restoreErr: service.ErrNotFound, wantStatus: http.StatusNotFound, wantBody: "expired"},
		{name: "storage error", restoreErr: assert.AnError, wantStatus: http.StatusInternalServerError, wantBody: "Couldn&#39;t read the backup"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := mocks.NewMockAccountImporter(t)
			imports.EXPECT().Restore(mock.Anything, id).Return(tt.restored, tt.restoreErr)
			req := authedRequest(t, http.MethodPost, "/settings/import/x/restore", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", id.String())
			w := httptest.NewRecorder()

			newImportHandler(imports).Restore(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
		})
	}
}

func newImportHandler(imports handlers.AccountImporter) *handlers.ImportHandler {
	return handlers.NewImportHandler(handlers.NewImportHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Imports: imports, Validate: httptransport.NewRequestValidator(), MaxBytes: 1 << 20,
	})
}

func multipartBody(t *testing.T, field string, data []byte) (io.Reader, string) {
	t.Helper()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(field, "export.zip")
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	return &buf, mw.FormDataContentType()
}
