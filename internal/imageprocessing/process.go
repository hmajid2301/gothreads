package imageprocessing

import (
	"bytes"
	"fmt"
	"image"
	"net/http"

	"github.com/disintegration/imaging"
)

const (
	MaxImageSize    = 15 << 20
	MaxPixels       = 20_000_000
	MaxUploadMemory = 32 << 20
)

var allowedContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

func ValidateImage(data []byte) error {
	ct := http.DetectContentType(data[:512])
	if !allowedContentTypes[ct] {
		return fmt.Errorf("invalid content type: %s", ct)
	}
	return nil
}

func ValidateDimensions(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width*cfg.Height > MaxPixels {
		return fmt.Errorf("image dimensions too large: %dx%d (max %d pixels)", cfg.Width, cfg.Height, MaxPixels)
	}
	return nil
}

func ProcessImage(data []byte) ([]byte, error) {
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	var buf bytes.Buffer
	if err := imaging.Encode(&buf, img, imaging.PNG); err != nil {
		return nil, fmt.Errorf("encode image: %w", err)
	}

	return buf.Bytes(), nil
}
