package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/middleware"
)

func TestUnitMetricsMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		path        string
		wantPattern string
		wantStatus  int
	}{
		{name: "uses the route pattern", path: "/items/abc", wantPattern: "GET /items/{id}", wantStatus: http.StatusTeapot},
		{name: "unknown path has no pattern", path: "/nope", wantPattern: "", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mux := http.NewServeMux()
			mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
			rec := &requestRecorder{}

			middleware.Metrics(mux, rec)(mux).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tt.path, nil))

			rec.mu.Lock()
			defer rec.mu.Unlock()
			assert.Equal(t, tt.wantPattern, rec.pattern)
			assert.Equal(t, tt.wantStatus, rec.status)
		})
	}
}

type requestRecorder struct {
	mu      sync.Mutex
	pattern string
	status  int
}

func (r *requestRecorder) Record(_ context.Context, req *http.Request, status int, _ time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pattern, r.status = req.Pattern, status
}
