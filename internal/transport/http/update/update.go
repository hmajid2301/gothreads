package update

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"gothreads/internal/buildversion"
	"gothreads/internal/transport/http/views/components"
)

// Header marks a response that carries the update toast, so it is added once and the service worker skips caching it.
const Header = "X-Gothreads-Update"

type Notice struct {
	logger *slog.Logger
}

func New(logger *slog.Logger) *Notice {
	return &Notice{logger: logger}
}

func (n *Notice) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isStale(r) || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			next.ServeHTTP(w, r)
			return
		}

		nw := &noticeWriter{ResponseWriter: w}
		next.ServeHTTP(nw, r)
		if !nw.wroteHeader {
			nw.WriteHeader(http.StatusOK)
		}
		if nw.appending {
			n.render(w, r)
		}
	})
}

func (n *Notice) Version(w http.ResponseWriter, r *http.Request) {
	if !isStale(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set(Header, "1")
	n.render(w, r)
}

func (n *Notice) render(w http.ResponseWriter, r *http.Request) {
	if err := components.UpdateToast(reloadHref(r)).Render(r.Context(), w); err != nil {
		n.logger.ErrorContext(r.Context(), "failed to render update toast", slog.Any("error", err))
	}
}

func isStale(r *http.Request) bool {
	page := r.Header.Get(buildversion.Header)
	running := buildversion.FromContext(r.Context())
	return r.Header.Get("HX-Request") == "true" && page != "" && running != "" && page != running
}

// A boosted GET is about to become the current page; anything else reloads the page the request came from.
func reloadHref(r *http.Request) string {
	if r.Method == http.MethodGet && r.Header.Get("HX-Boosted") == "true" {
		return r.URL.RequestURI()
	}
	u, err := url.Parse(r.Header.Get("HX-Current-URL"))
	if err != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	if u.RawQuery == "" {
		return u.Path
	}
	return fmt.Sprintf("%s?%s", u.Path, u.RawQuery)
}

type noticeWriter struct {
	http.ResponseWriter
	wroteHeader bool
	appending   bool
}

func (w *noticeWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if canAppend(code, w.Header()) {
		w.appending = true
		w.Header().Set(Header, "1")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *noticeWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *noticeWriter) Flush() {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *noticeWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func canAppend(code int, h http.Header) bool {
	if code < 200 || code >= 300 || code == http.StatusNoContent {
		return false
	}
	for _, k := range []string{Header, "HX-Redirect", "HX-Location", "HX-Refresh", "Content-Length"} {
		if h.Get(k) != "" {
			return false
		}
	}
	ct := h.Get("Content-Type")
	return ct == "" || strings.HasPrefix(ct, "text/html")
}
