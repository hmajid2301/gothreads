package imageprocessing

import (
	"bytes"
	"errors"
	"fmt"
	"image"
)

const (
	MaxUploadBytes  = 15 << 20
	MaxUploadPixels = 20_000_000
)

var (
	ErrTooManyPixels = errors.New("image has too many pixels")
	ErrUnreadable    = errors.New("image could not be read")
)

func CheckDimensions(data []byte, maxPixels int) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to read image dimensions: %w: %w", ErrUnreadable, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return fmt.Errorf("failed to read image dimensions: %w: %dx%d", ErrUnreadable, cfg.Width, cfg.Height)
	}
	// Division keeps huge header dimensions from overflowing int.
	if cfg.Width > maxPixels/cfg.Height {
		return fmt.Errorf("%w: %dx%d (max %d pixels)", ErrTooManyPixels, cfg.Width, cfg.Height, maxPixels)
	}
	return nil
}
