package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

const (
	importLockMessage            = "Import in progress"
	importLockCheckFailedMessage = "Couldn't save right now. Try again in a moment."
)

type AccountImporter interface {
	Stage(ctx context.Context, file *os.File) (service.Import, error)
	Get(ctx context.Context, id uuid.UUID) (service.Import, error)
	Confirm(ctx context.Context, id uuid.UUID) error
	OpenBackup(ctx context.Context, id uuid.UUID) (io.ReadCloser, service.Import, error)
	Restore(ctx context.Context, id uuid.UUID) (service.Import, error)
	Running(ctx context.Context) (bool, error)
}

type confirmImportRequest struct {
	Confirm string `json:"confirm" validate:"eq=REPLACE"`
}

type ImportHandler struct {
	logger   *slog.Logger
	imports  AccountImporter
	validate *validator.Validate
	maxBytes int64
}

type NewImportHandlerInput struct {
	Logger   *slog.Logger
	Imports  AccountImporter
	Validate *validator.Validate
	MaxBytes int64
}

func NewImportHandler(in NewImportHandlerInput) *ImportHandler {
	return &ImportHandler{logger: in.Logger, imports: in.Imports, validate: in.Validate, maxBytes: in.MaxBytes}
}

func (h *ImportHandler) WriteLock(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || strings.HasPrefix(r.URL.Path, "/settings/import") {
			next.ServeHTTP(w, r)
			return
		}
		running, err := h.imports.Running(r.Context())
		status, message := http.StatusLocked, importLockMessage
		switch {
		case err != nil:
			h.logger.ErrorContext(r.Context(), "failed to check for a running import", slog.Any("error", err))
			status, message = http.StatusServiceUnavailable, importLockCheckFailedMessage
		case !running:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			response.ErrorWithToast(w, r, status, message)
			return
		}
		http.Error(w, message, status)
	})
}

func (h *ImportHandler) Upload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tmp, err := h.receive(w, r)
	if err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig), errors.Is(err, service.ErrImportTooLarge):
			response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, fmt.Sprintf("The file is larger than %s", humanBytes(h.maxBytes)))
		case errors.Is(err, errNoImportFile):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose an export ZIP to import")
		default:
			h.logger.ErrorContext(ctx, "failed to receive import upload", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Couldn't read that file")
		}
		return
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	imp, err := h.imports.Stage(ctx, tmp)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to stage import", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't check that file. Try again later.")
		return
	}
	templ.Handler(pages.ImportSummary(imp)).ServeHTTP(w, r)
}

var errNoImportFile = errors.New("no import file")

func (h *ImportHandler) receive(w http.ResponseWriter, r *http.Request) (*os.File, error) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, fmt.Errorf("failed to read multipart body: %w", err)
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, errNoImportFile
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read multipart part: %w", err)
		}
		if part.FormName() != "file" {
			continue
		}
		tmp, err := os.CreateTemp("", "gothreads-upload-*.zip")
		if err != nil {
			return nil, fmt.Errorf("failed to create upload file: %w", err)
		}
		n, err := io.Copy(tmp, io.LimitReader(part, h.maxBytes+1))
		if err == nil && n > h.maxBytes {
			err = service.ErrImportTooLarge
		}
		if err == nil && n == 0 {
			err = errNoImportFile
		}
		if err == nil {
			_, err = tmp.Seek(0, io.SeekStart)
		}
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			return nil, err
		}
		return tmp, nil
	}
}

func (h *ImportHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imp, ok := h.load(w, r)
	if !ok {
		return
	}
	if imp.Status == service.ImportDone {
		if err := flash.Set(w, r, flash.Message{Kind: flash.ImportDone, IDs: []uuid.UUID{imp.ID}}); err != nil {
			h.logger.ErrorContext(ctx, "failed to set import flash", slog.Any("error", err))
		}
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Redirect", "/settings#data")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Redirect(w, r, "/settings#data", http.StatusSeeOther)
		return
	}
	templ.Handler(pages.ImportPage(imp)).ServeHTTP(w, r)
}

func (h *ImportHandler) Confirm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var req confirmImportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.ImportConfirmErrors))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}

	switch err := h.imports.Confirm(ctx, id); {
	case errors.Is(err, service.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, service.ErrImportRunning):
		response.ErrorWithToast(w, r, http.StatusConflict, "Another import is already running")
	case errors.Is(err, service.ErrImportNotReady):
		response.ErrorWithToast(w, r, http.StatusConflict, "This import can't be started. Upload the file again.")
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to confirm import", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't start the import. Try again later.")
	default:
		w.Header().Set("HX-Redirect", fmt.Sprintf("/settings/import/%s", id))
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *ImportHandler) Backup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	body, imp, err := h.imports.OpenBackup(ctx, id)
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to open import backup", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = body.Close() }()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="gothreads-backup-%s.zip"`, imp.CreatedAt.Format(time.DateOnly)))
	if _, err := io.Copy(w, body); err != nil {
		h.logger.WarnContext(ctx, "failed to stream import backup", slog.Any("error", err))
	}
}

func (h *ImportHandler) Restore(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	imp, err := h.imports.Restore(ctx, id)
	if errors.Is(err, service.ErrNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "That backup has expired")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to restore import backup", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't read the backup. Try again later.")
		return
	}
	templ.Handler(pages.ImportSummary(imp)).ServeHTTP(w, r)
}

func (h *ImportHandler) load(w http.ResponseWriter, r *http.Request) (service.Import, bool) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return service.Import{}, false
	}
	imp, err := h.imports.Get(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return service.Import{}, false
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to load import", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return service.Import{}, false
	}
	return imp, true
}

func humanBytes(n int64) string {
	const gib, mib = 1 << 30, 1 << 20
	if n >= gib && n%gib == 0 {
		return fmt.Sprintf("%d GiB", n/gib)
	}
	return fmt.Sprintf("%d MiB", n/mib)
}
