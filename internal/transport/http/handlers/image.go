package handlers

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net/http"

	"gothreads/internal/transport/http/response"
)

const (
	maxImageSize = 15 << 20
	maxPixels    = 20_000_000
)

var allowedContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

func validateImageType(data []byte) error {
	ct := http.DetectContentType(data[:512])
	if !allowedContentTypes[ct] {
		return fmt.Errorf("invalid content type: %s", ct)
	}
	return nil
}

func validateImageDimensions(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width*cfg.Height > maxPixels {
		return fmt.Errorf("failed to validate image dimensions: image too large: %dx%d (max %d pixels)", cfg.Width, cfg.Height, maxPixels)
	}
	return nil
}

func readImageUpload(logger *slog.Logger, w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	ctx := r.Context()
	if err := parseMultipartForm(r); err != nil {
		logger.ErrorContext(ctx, "failed to parse multipart form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File too large")
		return nil, false
	}

	file, _, err := r.FormFile("image")
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Photo is required")
		return nil, false
	}
	defer func() { _ = file.Close() }()

	imageData, err := io.ReadAll(io.LimitReader(file, maxImageSize+1))
	if err != nil {
		logger.ErrorContext(ctx, "failed to read photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo")
		return nil, false
	}
	if len(imageData) == 0 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Photo is required")
		return nil, false
	}
	if len(imageData) > maxImageSize {
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File too large")
		return nil, false
	}
	if len(imageData) < 512 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "File too small to validate")
		return nil, false
	}
	if err := validateImageType(imageData); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Unsupported image type")
		return nil, false
	}
	if err := validateImageDimensions(imageData); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Image too large")
		return nil, false
	}
	return imageData, true
}
