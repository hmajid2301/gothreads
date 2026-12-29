package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/buildversion"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitAssetURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		path    string
		want    string
	}{
		{name: "versioned stylesheet", version: "abc123def456", path: "/static/css/output.css", want: "/static/css/output.css?v=abc123def456"},
		{name: "versioned script", version: "abc123def456", path: "/static/vendor/htmx.org@2.0.11/dist/htmx.min.js", want: "/static/vendor/htmx.org@2.0.11/dist/htmx.min.js?v=abc123def456"},
		{name: "escapes the version", version: "a b&c", path: "/static/css/output.css", want: "/static/css/output.css?v=a+b%26c"},
		{name: "no version leaves the path alone", path: "/static/css/output.css", want: "/static/css/output.css"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			if tt.version != "" {
				ctx = buildversion.WithContext(ctx, tt.version)
			}

			assert.Equal(t, tt.want, components.AssetURL(ctx, tt.path))
		})
	}
}
