package imageprocessing

import (
	"bytes"
	"fmt"
	"image"
	"image/png"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/gav1d/avif"
)

const maxAVIFPixels = 20_000_000

func IsAVIF(data []byte) bool {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return false
	}
	brand := string(data[8:12])
	return brand == "avif" || brand == "avis"
}

// NormalizeUpload re-encodes AVIF, which shop sites often serve under a .jpg name,
// as JPEG (or PNG when it has transparency) so the rest of the pipeline only sees
// JPEG, PNG and WebP. Other data is returned unchanged.
func NormalizeUpload(data []byte) ([]byte, error) {
	if !IsAVIF(data) {
		return data, nil
	}
	img, err := avif.Decode(bytes.NewReader(data), avif.Options{AutoRotate: true, FrameSizeLimit: maxAVIFPixels})
	if err != nil {
		return nil, fmt.Errorf("failed to decode avif: %w", err)
	}

	var buf bytes.Buffer
	if opaque(img) {
		err = imaging.Encode(&buf, img, imaging.JPEG, imaging.JPEGQuality(90))
	} else {
		err = imaging.Encode(&buf, img, imaging.PNG, imaging.PNGCompressionLevel(png.DefaultCompression))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to encode converted avif: %w", err)
	}
	return buf.Bytes(), nil
}

func opaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}
