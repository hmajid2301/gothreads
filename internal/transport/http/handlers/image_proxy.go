package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"

	"gothreads/internal/service/imageprocessing"
)

type ImageStore interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
	PutImage(ctx context.Context, key string, data []byte, contentType string) error
}

type ImageProxyHandler struct {
	logger *slog.Logger
	store  ImageStore
}

func NewImageProxyHandler(logger *slog.Logger, store ImageStore) *ImageProxyHandler {
	return &ImageProxyHandler{logger: logger, store: store}
}

func (h *ImageProxyHandler) Serve(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	// Rendered share cards are only served through /s/{token}/og.png, which checks the link.
	if key == "" || strings.HasPrefix(path.Clean("/"+key), "/og/") {
		http.NotFound(w, r)
		return
	}

	thumb := thumbnailRequested(r)
	if thumb {
		thumbKey := imageprocessing.ThumbnailKey(key, imageprocessing.ThumbnailWidth)
		if data, contentType, err := h.store.GetImage(ctx, thumbKey); err == nil {
			writeImage(w, data, contentType)
			return
		}
	}

	data, contentType, err := h.store.GetImage(ctx, key)
	if err != nil {
		h.logger.WarnContext(ctx, "image not found", slog.String("key", key), slog.Any("error", err))
		http.NotFound(w, r)
		return
	}

	if thumb {
		if small, ok := h.createThumbnail(ctx, key, data); ok {
			writeImage(w, small.Data, small.ContentType)
			return
		}
	}
	writeImage(w, data, contentType)
}

func (h *ImageProxyHandler) createThumbnail(ctx context.Context, key string, data []byte) (imageprocessing.Thumb, bool) {
	small, resized, err := imageprocessing.Thumbnail(data, imageprocessing.ThumbnailWidth)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to create thumbnail", slog.String("key", key), slog.Any("error", err))
		return imageprocessing.Thumb{}, false
	}
	if !resized {
		return imageprocessing.Thumb{}, false
	}

	thumbKey := imageprocessing.ThumbnailKey(key, imageprocessing.ThumbnailWidth)
	if err := h.store.PutImage(ctx, thumbKey, small.Data, small.ContentType); err != nil {
		h.logger.WarnContext(ctx, "failed to store thumbnail", slog.String("key", thumbKey), slog.Any("error", err))
	}
	return small, true
}

func thumbnailRequested(r *http.Request) bool {
	w, err := strconv.Atoi(r.URL.Query().Get("w"))
	return err == nil && w == imageprocessing.ThumbnailWidth
}

func writeImage(w http.ResponseWriter, data []byte, contentType string) {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
