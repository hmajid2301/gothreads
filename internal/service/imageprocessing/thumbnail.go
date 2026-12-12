package imageprocessing

import (
	"bytes"
	"fmt"
	"image"
	"image/png"

	"github.com/disintegration/imaging"
)

const ThumbnailWidth = 480

func ThumbnailKey(key string, width int) string {
	return fmt.Sprintf("%s.w%d.png", key, width)
}

func Thumbnail(data []byte, width int) ([]byte, bool, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("failed to decode image: %w", err)
	}
	if cfg.Width <= width {
		return nil, false, nil
	}

	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, false, fmt.Errorf("failed to decode image: %w", err)
	}
	if img.Bounds().Dx() <= width {
		return nil, false, nil
	}

	var buf bytes.Buffer
	if err := imaging.Encode(&buf, imaging.Resize(img, width, 0, imaging.Lanczos), imaging.PNG, imaging.PNGCompressionLevel(png.BestCompression)); err != nil {
		return nil, false, fmt.Errorf("failed to encode thumbnail: %w", err)
	}
	if buf.Len() >= len(data) {
		return nil, false, nil
	}
	return buf.Bytes(), true, nil
}
