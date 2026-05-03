//go:build !dev

package http

import (
	"io/fs"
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
