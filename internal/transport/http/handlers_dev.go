//go:build dev

package http

import (
	"io/fs"
	"net/http"
	"net/http/pprof"
	"os"

	"github.com/aarol/reload"
	"github.com/go-pkgz/routegroup"
)

func (s *Server) registerDebugRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
}

func (s *Server) wrapWithReload(handler http.Handler) http.Handler {
	reloader := reload.New(
		"internal/transport/http/views",
		"static/css/output.css",
	)
	return reloader.Handle(handler)
}

func (s *Server) staticFS() fs.FS {
	return os.DirFS("static")
}

// Dev builds hash ./static once at startup.
func (s *Server) requestVersion(*http.Request) string {
	return s.version
}

func (s *Server) serveStaticFiles(router *routegroup.Bundle) {
	router.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))
}
