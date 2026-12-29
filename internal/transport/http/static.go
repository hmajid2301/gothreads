package http

import (
	"bytes"
	"io/fs"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"

	"gothreads/internal/buildversion"
)

const versionPlaceholder = `"__GOTHREADS_VERSION__"`

func (s *Server) computeVersion() string {
	info, _ := debug.ReadBuildInfo()
	v, err := buildversion.Compute(s.static, buildversion.Revision(info, s.build.Commit))
	if err != nil {
		s.logger.Error("failed to compute build version", slog.Any("error", err))
		return ""
	}
	return v
}

func withVersion(version func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(buildversion.WithContext(r.Context(), version(r))))
		})
	}
}

func immutableStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.URL.Query().Get("v"); v != "" && v == buildversion.FromContext(r.Context()) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		next.ServeHTTP(w, r)
	})
}

// Every deploy changes the worker bytes, so browsers install the new worker and drop the old caches.
func (s *Server) serveServiceWorker(w http.ResponseWriter, r *http.Request) {
	body, err := fs.ReadFile(s.static, "service-worker.js")
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to read service worker", slog.Any("error", err))
		http.Error(w, "failed to read service worker", http.StatusInternalServerError)
		return
	}
	v := buildversion.FromContext(r.Context())
	if v == "" {
		v = "dev"
	}
	body = bytes.ReplaceAll(body, []byte(versionPlaceholder), []byte(strconv.Quote(v)))

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if _, err := w.Write(body); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to write service worker", slog.Any("error", err))
	}
}

