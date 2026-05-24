package sse_test

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/sse"
)

func TestUnitSetHeaders(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()

	sse.SetHeaders(w)

	require.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
	require.Equal(t, "no-cache", w.Header().Get("Cache-Control"))
	require.Equal(t, "keep-alive", w.Header().Get("Connection"))
}

func TestUnitWriteMessage(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()

	err := sse.WriteMessage(w, "one\ntwo")
	require.NoError(t, err)
	require.Equal(t, "data: one\ndata: two\n\n", w.Body.String())
}

func TestUnitWriteMessage_EmptyPayload(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()

	err := sse.WriteMessage(w, "")
	require.NoError(t, err)
	require.Equal(t, "data: \n\n", w.Body.String())
}
