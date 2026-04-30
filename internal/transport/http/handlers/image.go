package handlers

import (
	"bytes"
	"fmt"
	"image"
	"net/http"
)

const (
	maxImageSize    = 15 << 20
	maxPixels       = 20_000_000
	maxUploadMemory = 32 << 20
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
