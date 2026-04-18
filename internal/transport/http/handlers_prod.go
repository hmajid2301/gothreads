//go:build !dev

package http

import (
	"net/http"

	"github.com/go-pkgz/routegroup"
)

func (s *Server) registerDebugRoutes(mux *http.ServeMux) {}

func (s *Server) wrapWithReload(handler http.Handler) http.Handler {
	return handler
}

func (s *Server) serveStaticFiles(router *routegroup.Bundle) {
	router.Handle("/static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "static files not available in production build (use embed)", http.StatusNotImplemented)
	})))
}
