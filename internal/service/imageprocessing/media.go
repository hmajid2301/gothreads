package imageprocessing

import "net/http"

// sniffLen is the maximum number of bytes content sniffing considers.
const sniffLen = 512

// Media describes the detected type of raw image bytes.
type Media struct {
	ContentType string
	Extension   string
}

// DetectMedia sniffs the content type of data and maps it to a storage file extension.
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
