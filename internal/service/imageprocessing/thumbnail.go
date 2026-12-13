package imageprocessing

import (
	"bytes"
	"fmt"
	"image"
	"image/png"

	"github.com/disintegration/imaging"
)

const ThumbnailWidth = 480

const thumbnailJPEGQuality = 82

type Thumb struct {
	Data        []byte
	ContentType string
}

// ThumbnailKey is where a thumbnail is cached. The format suffix is omitted because
// opaque photos are stored as JPEG and transparent cut-outs as PNG.
func ThumbnailKey(key string, width int) string {
	return fmt.Sprintf("%s.thumb%d", key, width)
}

// ThumbnailKeys lists every cache key a thumbnail may live under, including the
// legacy PNG key, so deletes leave nothing behind.
func ThumbnailKeys(key string, width int) []string {
	return []string{ThumbnailKey(key, width), fmt.Sprintf("%s.w%d.png", key, width)}
}

func Thumbnail(data []byte, width int) (Thumb, bool, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Thumb{}, false, fmt.Errorf("failed to decode image: %w", err)
	}
	if cfg.Width <= width {
		return Thumb{}, false, nil
	}

	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return Thumb{}, false, fmt.Errorf("failed to decode image: %w", err)
	}
	if img.Bounds().Dx() <= width {
		return Thumb{}, false, nil
	}

	small := imaging.Resize(img, width, 0, imaging.Lanczos)
	thumb := Thumb{ContentType: "image/png"}
	var buf bytes.Buffer
	if small.Opaque() {
		thumb.ContentType = "image/jpeg"
		err = imaging.Encode(&buf, small, imaging.JPEG, imaging.JPEGQuality(thumbnailJPEGQuality))
	} else {
		err = imaging.Encode(&buf, small, imaging.PNG, imaging.PNGCompressionLevel(png.DefaultCompression))
	}
	if err != nil {
		return Thumb{}, false, fmt.Errorf("failed to encode thumbnail: %w", err)
	}
	if buf.Len() >= len(data) {
		return Thumb{}, false, nil
	}
	thumb.Data = buf.Bytes()
	return thumb, true, nil
}
