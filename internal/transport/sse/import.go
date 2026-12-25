package sse

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

type ImportProgressReader interface {
	Get(ctx context.Context, id uuid.UUID) (service.Import, error)
}

type ImportHandler struct {
	logger  *slog.Logger
	imports ImportProgressReader
	poll    time.Duration
}

func NewImportHandler(logger *slog.Logger, imports ImportProgressReader) *ImportHandler {
	return &ImportHandler{logger: logger, imports: imports, poll: time.Second}
}

func (h *ImportHandler) StreamEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	SetHeaders(w)
	flusher.Flush()

	ticker := time.NewTicker(h.poll)
	defer ticker.Stop()

	var last service.ImportStep
	var lastStatus service.ImportStatus
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			imp, err := h.imports.Get(ctx, id)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to poll import", slog.Any("error", err))
				return
			}
			if imp.Stage == last && imp.Status == lastStatus {
				continue
			}
			last, lastStatus = imp.Stage, imp.Status
			payload, err := renderSSEComponent(ctx, pages.ImportProgress(imp))
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to render import progress", slog.Any("error", err))
				return
			}
			if err := WriteMessage(w, payload); err != nil {
				h.logger.ErrorContext(ctx, "failed to write import progress sse message", slog.Any("error", err))
				return
			}
			flusher.Flush()
			if imp.Status != service.ImportRunning {
				return
			}
		}
	}
}
