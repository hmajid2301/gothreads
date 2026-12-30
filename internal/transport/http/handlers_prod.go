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

func devClock(next http.Handler) http.Handler {
	return next
}

func (s *Server) staticFS() fs.FS {
	sub, err := fs.Sub(s.build.StaticFiles, "static")
	if err != nil {
		panic(err)
	}
	return sub
}

func (s *Server) requestVersion(*http.Request) string {
	return s.version
}

func (s *Server) serveStaticFiles(router *routegroup.Bundle) {
	router.Handle("/static/", http.StripPrefix("/static/", immutableStatic(http.FileServer(http.FS(s.static)))))
}
