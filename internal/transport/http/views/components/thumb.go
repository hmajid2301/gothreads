package components

import (
	"fmt"
	"strings"

	"gothreads/internal/service/imageprocessing"
)

func Thumb(url string) string {
	if !strings.HasPrefix(url, "/images/") || strings.Contains(url, "?") {
		return url
	}
	return fmt.Sprintf("%s?w=%d", url, imageprocessing.ThumbnailWidth)
}
