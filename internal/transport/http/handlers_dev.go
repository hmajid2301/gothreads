//go:build dev

package http

import (
	"io/fs"
	"net/http"
	"net/http/pprof"
	"os"
	"time"

	"github.com/aarol/reload"
	"github.com/go-pkgz/routegroup"

	"gothreads/internal/clock"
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

// Dev builds hash ./static once at startup. The cookie lets e2e tests pretend a deploy happened for one browser.
func (s *Server) requestVersion(r *http.Request) string {
	if c, err := r.Cookie(devVersionCookie); err == nil && c.Value != "" {
		return c.Value
	}
	return s.version
}

const devVersionCookie = "gothreads_dev_version"

// Lets an e2e test pin "now" for one browser, e.g. to run just after midnight.
func devClock(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(devNowCookie); err == nil {
			if now, err := time.Parse(time.RFC3339, c.Value); err == nil {
				r = r.WithContext(clock.WithNow(r.Context(), now))
			}
		}
		next.ServeHTTP(w, r)
	})
}

const devNowCookie = "gothreads_dev_now"

func (s *Server) serveStaticFiles(router *routegroup.Bundle) {
	router.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))
}
