package components

import (
	"context"
	"fmt"
	"net/url"

	"gothreads/internal/buildversion"
)

func AssetURL(ctx context.Context, path string) string {
	v := buildversion.FromContext(ctx)
	if v == "" {
		return path
	}
	return fmt.Sprintf("%s?v=%s", path, url.QueryEscape(v))
}
