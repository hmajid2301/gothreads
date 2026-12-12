package pages_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitFromLinkPreviewUploadTile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		details service.ProductDetails
	}{
		{name: "with scraped photos", details: service.ProductDetails{Title: "Chinos", ImageURLs: []string{"https://cdn.example.com/a.jpg"}}},
		{name: "without scraped photos", details: service.ProductDetails{Title: "Chinos"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.FromLinkPreview(tt.details, "https://shop.example/p/1").Render(t.Context(), &buf))
			html := buf.String()

			assert.Contains(t, html, "Upload your own")
			assert.Contains(t, html, `hx-encoding="multipart/form-data"`)
			assert.Contains(t, html, `type="file" name="image" accept="image/jpeg,image/png,image/webp"`)
			assert.Contains(t, html, `name="image_url"`)
		})
	}
}
