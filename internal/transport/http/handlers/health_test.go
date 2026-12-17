package handlers_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/telemetry"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitHealthHandler(t *testing.T) {
	t.Parallel()

	backlog := []telemetry.QueueBacklog{
		{Queue: "ai", State: "available", Jobs: 3, OldestSeconds: 42},
		{Queue: "ai", State: "running", Jobs: 1},
		{Queue: "default", State: "retryable", Jobs: 2},
	}
	tests := []struct {
		name       string
		pingErr    error
		backlog    []telemetry.QueueBacklog
		backlogErr error
		readsQueue bool
		wantStatus int
		want       map[string]any
	}{
		{
			name: "healthy with queues", backlog: backlog, readsQueue: true, wantStatus: http.StatusOK,
			want: map[string]any{
				"status": "ok", "database": "ok", "version": "v1",
				"queues": map[string]any{
					"ai":      map[string]any{"available": float64(3), "running": float64(1), "retryable": float64(0), "scheduled": float64(0), "oldest_available_seconds": float64(42)},
					"default": map[string]any{"available": float64(0), "running": float64(0), "retryable": float64(2), "scheduled": float64(0), "oldest_available_seconds": float64(0)},
				},
			},
		},
		{
			name: "database down is 503", pingErr: assert.AnError, wantStatus: http.StatusServiceUnavailable,
			want: map[string]any{"status": "unavailable", "database": "unavailable"},
		},
		{
			name: "backlog error still healthy", backlogErr: assert.AnError, readsQueue: true, wantStatus: http.StatusOK,
			want: map[string]any{"status": "ok", "database": "ok"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := mocks.NewMockDBPinger(t)
			db.EXPECT().Ping(mock.Anything).Return(tt.pingErr)
			reader := mocks.NewMockBacklogReader(t)
			if tt.readsQueue {
				reader.EXPECT().Backlog(mock.Anything).Return(tt.backlog, tt.backlogErr)
			}
			h := handlers.NewHealthHandler(handlers.NewHealthHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: db, Backlog: reader, Build: handlers.HealthBuild{Version: "v1"},
			})

			w := httptest.NewRecorder()
			h.Health(w, httptest.NewRequest(http.MethodGet, "/health", nil))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
			var got map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			for k, v := range tt.want {
				assert.Equal(t, v, got[k], k)
			}
			if tt.backlogErr != nil || tt.pingErr != nil {
				assert.NotContains(t, got, "queues")
			}
		})
	}
}
