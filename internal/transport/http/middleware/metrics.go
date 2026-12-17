package middleware

import (
	"context"
	"net/http"
	"time"
)

type RequestRecorder interface {
	Record(ctx context.Context, r *http.Request, status int, elapsed time.Duration)
}

func Metrics(mux *http.ServeMux, recorder RequestRecorder) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := newResponseWriter(w)
			next.ServeHTTP(rw, r)
			status := rw.statusCode
			if status == 0 {
				status = http.StatusOK
			}
			routed := r
			if r.Pattern == "" {
				if _, pattern := mux.Handler(r); pattern != "" {
					routed = r.Clone(r.Context())
					routed.Pattern = pattern
				}
			}
			recorder.Record(r.Context(), routed, status, time.Since(start))
		})
	}
}
