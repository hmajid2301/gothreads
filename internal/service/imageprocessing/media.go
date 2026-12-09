package imageprocessing

import "net/http"

const sniffLen = 512

type Media struct {
	ContentType string
	Extension   string
}

func DetectMedia(data []byte) Media {
	ct := http.DetectContentType(data[:min(sniffLen, len(data))])

	return Media{ContentType: ct, Extension: extensionFor(ct)}
}

func extensionFor(ct string) string {
	switch ct {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ".bin"
	}
}
