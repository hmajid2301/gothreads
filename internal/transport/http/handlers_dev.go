//go:build dev

package http

import (
	"net/http"
	"net/http/pprof"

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

func (s *Server) serveStaticFiles(router *routegroup.Bundle) {
	router.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))
}

func (s *Server) serveServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, "./static/service-worker.js")
}
