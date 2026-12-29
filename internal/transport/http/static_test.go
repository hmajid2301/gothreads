package http

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/buildversion"
)

func TestUnitImmutableStatic(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{"css/output.css": {Data: []byte("body{}")}}

	tests := []struct {
		name      string
		target    string
		wantCache string
	}{
		{name: "matching version is immutable", target: "/static/css/output.css?v=abc123def456", wantCache: "public, max-age=31536000, immutable"},
		{name: "old version is not", target: "/static/css/output.css?v=000000000000"},
		{name: "no version is not", target: "/static/css/output.css"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := withVersion(constVersion("abc123def456"))(http.StripPrefix("/static/", immutableStatic(http.FileServer(http.FS(files)))))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.target, nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "body{}", rec.Body.String())
			assert.Equal(t, tt.wantCache, rec.Header().Get("Cache-Control"))
		})
	}
}

func TestUnitServeServiceWorker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		want    []string
	}{
		{
			name:    "injects the build version",
			version: "abc123def456",
			want:    []string{`const VERSION = "abc123def456";`, "const STATIC_CACHE = `gothreads-static-${VERSION}`;", "const PAGES_CACHE = `gothreads-pages-${VERSION}`;", `const QUEUE_DB = "gothreads-offline";`},
		},
		{
			name:    "falls back to dev without a version",
			version: "",
			want:    []string{`const VERSION = "dev";`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := &Server{logger: slog.New(slog.DiscardHandler), static: os.DirFS(repoStatic(t))}
			req := httptest.NewRequestWithContext(buildversion.WithContext(t.Context(), tt.version), http.MethodGet, "/service-worker.js", nil)
			rec := httptest.NewRecorder()

			s.serveServiceWorker(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
			assert.Contains(t, rec.Header().Get("Content-Type"), "application/javascript")
			body := rec.Body.String()
			for _, w := range tt.want {
				assert.Contains(t, body, w)
			}
			assert.NotContains(t, body, versionPlaceholder)
		})
	}
}

func constVersion(v string) func(*http.Request) string {
	return func(*http.Request) string { return v }
}

func repoStatic(t *testing.T) string {
	t.Helper()

	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "static"))
	require.NoError(t, err)
	return dir
}
