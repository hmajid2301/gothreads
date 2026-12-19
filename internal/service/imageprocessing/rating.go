package imageprocessing

import (
	"bytes"
	"errors"
	"fmt"
	"image"

	"github.com/disintegration/imaging"
)

func RatingImage(data []byte) (Thumb, error) {
	const maxPixels = 25_000_000
	const maxSide = 768
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Thumb{}, fmt.Errorf("failed to decode rating photo header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return Thumb{}, errors.New("rating photo exceeds pixel limit")
	}
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return Thumb{}, fmt.Errorf("failed to decode rating photo: %w", err)
	}
	if img.Bounds().Dx() > maxSide || img.Bounds().Dy() > maxSide {
		img = imaging.Fit(img, maxSide, maxSide, imaging.Lanczos)
	}
	img = imaging.Overlay(imaging.New(img.Bounds().Dx(), img.Bounds().Dy(), image.White), img, image.Point{}, 1)
	var b bytes.Buffer
	if err := imaging.Encode(&b, img, imaging.JPEG, imaging.JPEGQuality(82)); err != nil {
		return Thumb{}, fmt.Errorf("failed to encode rating photo: %w", err)
	}
	return Thumb{Data: b.Bytes(), ContentType: "image/jpeg"}, nil
}
