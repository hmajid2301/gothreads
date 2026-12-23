package handlers

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net/http"

	_ "golang.org/x/image/webp"

	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/transport/http/response"
)

const unsupportedImageMessage = "Only JPG, PNG or WebP allowed"


const (
	maxImageSize = 15 << 20
	maxPixels    = 20_000_000
)

var allowedContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

func normalizeImage(data []byte) ([]byte, error) {
	if !imageprocessing.IsAVIF(data) {
		return data, validateImageType(data)
	}
	if err := validateImageDimensions(data); err != nil {
		return nil, err
	}
	converted, err := imageprocessing.NormalizeUpload(data)
	if err != nil {
		return nil, fmt.Errorf("failed to convert avif upload: %w", err)
	}
	return converted, nil
}

func validateImageType(data []byte) error {
	ct := http.DetectContentType(data)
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
	imageData, err = normalizeImage(imageData)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, unsupportedImageMessage)
		return nil, false
	}
	if err := validateImageDimensions(imageData); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Image too large")
		return nil, false
	}
	return imageData, true
}
