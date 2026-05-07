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
			_, _ = w.Write([]byte("clean-image-data"))
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL)
		result, err := client.RemoveBackground(context.Background(), []byte("raw-image"))
		require.NoError(t, err)
		assert.Equal(t, []byte("clean-image-data"), result)
	})

	t.Run("server error", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL)
		_, err := client.RemoveBackground(context.Background(), []byte("raw-image"))
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected status 500")
	})

	t.Run("connection refused", func(t *testing.T) {
		t.Parallel()

		client := NewRembgClient("http://127.0.0.1:0")
		_, err := client.RemoveBackground(context.Background(), []byte("raw-image"))
		assert.Error(t, err)
	})

	t.Run("cancelled context", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		client := NewRembgClient("http://127.0.0.1:0")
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

		client := NewRembgClient(srv.URL)
		assert.True(t, client.IsAvailable(context.Background()))
	})

	t.Run("unavailable", func(t *testing.T) {
		t.Parallel()

		client := NewRembgClient("http://127.0.0.1:0")
		assert.False(t, client.IsAvailable(context.Background()))
	})

	t.Run("server error returns false", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		client := NewRembgClient(srv.URL)
		assert.False(t, client.IsAvailable(context.Background()))
	})
}
