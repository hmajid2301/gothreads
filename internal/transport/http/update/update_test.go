package update_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/buildversion"
	"gothreads/internal/transport/http/update"
)

const (
	current = "new111111111"
	stale   = "old000000000"
	toastID = `id="update-toast"`
)

func TestUnitMiddleware(t *testing.T) {
	t.Parallel()

	htmlBody := func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<section id="list">items</section>`)
	}

	tests := []struct {
		name       string
		path       string
		headers    map[string]string
		handler    http.HandlerFunc
		wantToast  bool
		wantStatus int
		wantBody   string
		wantHref   string
	}{
		{
			name:      "stale htmx request gets the toast after the fragment",
			path:      "/items?page=2",
			headers:   map[string]string{"HX-Request": "true", buildversion.Header: stale, "HX-Current-URL": "http://localhost/wardrobe?q=navy"},
			handler:   htmlBody,
			wantToast: true, wantStatus: http.StatusOK, wantBody: `<section id="list">items</section>`,
			wantHref: `href="/wardrobe?q=navy"`,
		},
		{
			name:      "boosted navigation reloads the page it navigated to",
			path:      "/calendar?week=2026-12-28",
			headers:   map[string]string{"HX-Request": "true", "HX-Boosted": "true", buildversion.Header: stale, "HX-Current-URL": "http://localhost/wardrobe"},
			handler:   htmlBody,
			wantToast: true, wantStatus: http.StatusOK,
			wantHref: `href="/calendar?week=2026-12-28"`,
		},
		{
			name:      "reload stays on this site",
			path:      "/items",
			headers:   map[string]string{"HX-Request": "true", buildversion.Header: stale, "HX-Current-URL": "https://evil.example//phish"},
			handler:   htmlBody,
			wantToast: true, wantStatus: http.StatusOK,
			wantHref: `href="/"`,
		},
		{
			name:      "response that keeps its target still gets the toast",
			path:      "/items",
			headers:   map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler:   func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("HX-Reswap", "none"); htmlBody(w, nil) },
			wantToast: true, wantStatus: http.StatusOK,
		},
		{
			name:      "empty response gets the toast",
			path:      "/items",
			headers:   map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler:   func(http.ResponseWriter, *http.Request) {},
			wantToast: true, wantStatus: http.StatusOK,
		},
		{
			name:       "current version is left alone",
			path:       "/items",
			headers:    map[string]string{"HX-Request": "true", buildversion.Header: current},
			handler:    htmlBody,
			wantStatus: http.StatusOK, wantBody: `<section id="list">items</section>`,
		},
		{
			name:       "missing version header is left alone",
			path:       "/items",
			headers:    map[string]string{"HX-Request": "true"},
			handler:    htmlBody,
			wantStatus: http.StatusOK,
		},
		{
			name:       "full page load is left alone",
			path:       "/items",
			headers:    map[string]string{buildversion.Header: stale},
			handler:    htmlBody,
			wantStatus: http.StatusOK,
		},
		{
			name:       "no content stays empty",
			path:       "/items",
			headers:    map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler:    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "errors are left alone",
			path:       "/items",
			headers:    map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler:    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) },
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "redirects are left alone",
			path:       "/items",
			headers:    map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler:    func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("HX-Redirect", "/wardrobe") },
			wantStatus: http.StatusOK,
		},
		{
			name:    "event streams are left alone",
			path:    "/items/uploads/events",
			headers: map[string]string{"HX-Request": "true", buildversion.Header: stale, "Accept": "text/event-stream"},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: hi\n\n")
			},
			wantStatus: http.StatusOK, wantBody: "data: hi\n\n",
		},
		{
			name:    "json is left alone",
			path:    "/items",
			headers: map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, "{}")
			},
			wantStatus: http.StatusOK, wantBody: "{}",
		},
		{
			name:    "fixed length bodies are left alone",
			path:    "/items",
			headers: map[string]string{"HX-Request": "true", buildversion.Header: stale},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "2")
				_, _ = io.WriteString(w, "ok")
			},
			wantStatus: http.StatusOK, wantBody: "ok",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			notice := update.New(slog.New(slog.DiscardHandler))
			req := newRequest(t, tt.path, tt.headers)
			rec := httptest.NewRecorder()

			notice.Middleware(tt.handler).ServeHTTP(rec, req)

			body := rec.Body.String()
			assert.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantToast {
				assert.Equal(t, 1, strings.Count(body, toastID))
				assert.Equal(t, "1", rec.Header().Get(update.Header))
				assert.Contains(t, body, "Go Threads has been updated")
				assert.Contains(t, body, `hx-boost="false"`)
				if tt.wantBody != "" {
					assert.True(t, strings.HasPrefix(body, tt.wantBody), body)
				}
			} else {
				assert.NotContains(t, body, toastID)
				assert.Empty(t, rec.Header().Get(update.Header))
				if tt.wantBody != "" {
					assert.Equal(t, tt.wantBody, body)
				}
			}
			if tt.wantHref != "" {
				assert.Contains(t, body, tt.wantHref)
			}
		})
	}
}

func TestUnitMiddlewareAddsTheToastOnce(t *testing.T) {
	t.Parallel()

	notice := update.New(slog.New(slog.DiscardHandler))
	req := newRequest(t, "/version", map[string]string{"HX-Request": "true", buildversion.Header: stale})
	rec := httptest.NewRecorder()

	notice.Middleware(http.HandlerFunc(notice.Version)).ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1, strings.Count(rec.Body.String(), toastID))
}

func TestUnitVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		headers    map[string]string
		wantStatus int
		wantToast  bool
	}{
		{name: "stale page gets the toast", headers: map[string]string{"HX-Request": "true", buildversion.Header: stale, "HX-Current-URL": "http://localhost/outfits"}, wantStatus: http.StatusOK, wantToast: true},
		{name: "current page gets no content", headers: map[string]string{"HX-Request": "true", buildversion.Header: current}, wantStatus: http.StatusNoContent},
		{name: "page that already showed the toast gets no content", headers: map[string]string{"HX-Request": "true"}, wantStatus: http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			notice := update.New(slog.New(slog.DiscardHandler))
			req := newRequest(t, "/version", tt.headers)
			rec := httptest.NewRecorder()

			notice.Version(rec, req)

			require.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantToast {
				assert.Contains(t, rec.Body.String(), toastID)
				assert.Contains(t, rec.Body.String(), `href="/outfits"`)
				assert.Equal(t, "1", rec.Header().Get(update.Header))
			} else {
				assert.Empty(t, rec.Body.String())
			}
		})
	}
}

func newRequest(t *testing.T, path string, headers map[string]string) *http.Request {
	t.Helper()

	req := httptest.NewRequestWithContext(buildversion.WithContext(t.Context(), current), http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req
}
