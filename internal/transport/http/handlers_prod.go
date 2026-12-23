//go:build !dev

package http

import (
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/go-pkgz/routegroup"
)

func (s *Server) registerDebugRoutes(mux *http.ServeMux) {}

func (s *Server) wrapWithReload(handler http.Handler) http.Handler {
	return handler
}

func (s *Server) serveStaticFiles(router *routegroup.Bundle) {
	sub, err := fs.Sub(s.build.StaticFiles, "static")
	if err != nil {
		panic(err)
	}
	router.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
}

func (s *Server) serveServiceWorker(w http.ResponseWriter, _ *http.Request) {
	body, err := fs.ReadFile(s.build.StaticFiles, "static/service-worker.js")
	if err != nil {
		s.logger.Error("failed to read service worker", slog.Any("error", err))
		http.Error(w, "failed to read service worker", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if _, err := w.Write(body); err != nil {
		s.logger.Error("failed to write service worker", slog.Any("error", err))
	}
}
