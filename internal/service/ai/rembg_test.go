package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRembgClient_RemoveBackground(t *testing.T) {
	t.Parallel()

	t.Run("successful removal", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/remove", r.URL.Path)
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "u2net", r.FormValue("model"))
			_, _ = w.Write([]byte("clean-image-data"))
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL, "u2net")
		result, err := client.RemoveBackground(t.Context(), []byte("raw-image"))
		require.NoError(t, err)
		assert.Equal(t, []byte("clean-image-data"), result)
	})

	t.Run("server error", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL, "u2net")
		_, err := client.RemoveBackground(t.Context(), []byte("raw-image"))
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected status 500")
	})

	t.Run("connection refused", func(t *testing.T) {
		t.Parallel()

		client := NewRembgClient("http://127.0.0.1:0", "u2net")
		_, err := client.RemoveBackground(t.Context(), []byte("raw-image"))
		assert.Error(t, err)
	})

	t.Run("cancelled context", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		client := NewRembgClient("http://127.0.0.1:0", "u2net")
		_, err := client.RemoveBackground(ctx, []byte("raw-image"))
		assert.Error(t, err)
	})
}

func TestRembgClient_IsAvailable(t *testing.T) {
	t.Parallel()

	t.Run("available", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL, "u2net")
		assert.True(t, client.IsAvailable(t.Context()))
	})

	t.Run("unavailable", func(t *testing.T) {
		t.Parallel()

		client := NewRembgClient("http://127.0.0.1:0", "u2net")
		assert.False(t, client.IsAvailable(t.Context()))
	})

	t.Run("server error returns false", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL, "u2net")
		assert.False(t, client.IsAvailable(t.Context()))
	})
}
