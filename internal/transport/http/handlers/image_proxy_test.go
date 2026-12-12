package handlers_test

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitImageProxy_Serve(t *testing.T) {
	t.Parallel()

	const key = "items/u/shirt.png"
	const thumbKey = "items/u/shirt.png.w480.png"
	large := pngOfWidth(t, 1200)
	small := pngOfWidth(t, 200)

	tests := []struct {
		name      string
		url       string
		setup     func(*mocks.MockImageStore)
		wantCode  int
		wantBody  []byte
		wantWidth int
	}{
		{
			name: "serves the original without w",
			url:  "/images/" + key,
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, key).Return(large, "image/png", nil)
			},
			wantCode: http.StatusOK,
			wantBody: large,
		},
		{
			name: "serves a stored thumbnail",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(small, "image/png", nil)
			},
			wantCode: http.StatusOK,
			wantBody: small,
		},
		{
			name: "creates and stores a missing thumbnail",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(nil, "", assert.AnError)
				s.EXPECT().GetImage(mock.Anything, key).Return(large, "image/png", nil)
				s.EXPECT().PutImage(mock.Anything, thumbKey, mock.Anything, "image/png").Return(nil)
			},
			wantCode:  http.StatusOK,
			wantWidth: 480,
		},
		{
			name: "serves the original when it is already small",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(nil, "", assert.AnError)
				s.EXPECT().GetImage(mock.Anything, key).Return(small, "image/png", nil)
			},
			wantCode: http.StatusOK,
			wantBody: small,
		},
		{
			name: "serves the original when resizing fails",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(nil, "", assert.AnError)
				s.EXPECT().GetImage(mock.Anything, key).Return([]byte("not an image"), "image/png", nil)
			},
			wantCode: http.StatusOK,
			wantBody: []byte("not an image"),
		},
		{
			name: "still serves the thumbnail when storing it fails",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(nil, "", assert.AnError)
				s.EXPECT().GetImage(mock.Anything, key).Return(large, "image/png", nil)
				s.EXPECT().PutImage(mock.Anything, thumbKey, mock.Anything, "image/png").Return(assert.AnError)
			},
			wantCode:  http.StatusOK,
			wantWidth: 480,
		},
		{
			name: "ignores unsupported widths",
			url:  "/images/" + key + "?w=999",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, key).Return(large, "image/png", nil)
			},
			wantCode: http.StatusOK,
			wantBody: large,
		},
		{
			name: "missing original is a 404",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(nil, "", assert.AnError)
				s.EXPECT().GetImage(mock.Anything, key).Return(nil, "", assert.AnError)
			},
			wantCode: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImageStore(t)
			tt.setup(store)
			handler := handlers.NewImageProxyHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), store)

			req := httptest.NewRequest(http.MethodGet, tt.url, nil)
			req.SetPathValue("key", key)
			w := httptest.NewRecorder()
			handler.Serve(w, req)

			require.Equal(t, tt.wantCode, w.Code)
			if tt.wantCode != http.StatusOK {
				return
			}
			assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			if tt.wantBody != nil {
				assert.Equal(t, tt.wantBody, w.Body.Bytes())
			}
			if tt.wantWidth != 0 {
				assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
				cfg, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
				require.NoError(t, err)
				assert.Equal(t, tt.wantWidth, cfg.Width)
			}
		})
	}
}

func pngOfWidth(t *testing.T, width int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, width, width/2))))
	return buf.Bytes()
}
