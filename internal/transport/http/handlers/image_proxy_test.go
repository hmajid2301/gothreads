package handlers_test

import (
	"bytes"
	"image"
	_ "image/jpeg"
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
	const thumbKey = "items/u/shirt.png.thumb480"
	large := pngOfWidth(t, 1200)
	small := pngOfWidth(t, 200)
	photo := opaquePhotoPNG(t, 1200)

	tests := []struct {
		name      string
		url       string
		setup     func(*mocks.MockImageStore)
		wantCode  int
		wantBody  []byte
		wantWidth int
		wantType  string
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
			wantType: "image/png",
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
			wantType:  "image/png",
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
			wantType:  "image/png",
		},
		{
			name: "creates a jpeg thumbnail for an opaque photo",
			url:  "/images/" + key + "?w=480",
			setup: func(s *mocks.MockImageStore) {
				s.EXPECT().GetImage(mock.Anything, thumbKey).Return(nil, "", assert.AnError)
				s.EXPECT().GetImage(mock.Anything, key).Return(photo, "image/png", nil)
				s.EXPECT().PutImage(mock.Anything, thumbKey, mock.Anything, "image/jpeg").Return(nil)
			},
			wantCode:  http.StatusOK,
			wantWidth: 480,
			wantType:  "image/jpeg",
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
			if tt.wantType != "" {
				assert.Equal(t, tt.wantType, w.Header().Get("Content-Type"))
			}
			if tt.wantWidth != 0 {
				cfg, _, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
				require.NoError(t, err)
				assert.Equal(t, tt.wantWidth, cfg.Width)
			}
		})
	}
}

func TestUnitImageProxy_HidesOGCards(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
	}{
		{name: "og card key", url: "/images/og/0190a8a0-0000-7000-8000-000000000001/0190a8a0-0000-7000-8000-0000000000aa/abc.png"},
		{name: "og card thumbnail", url: "/images/og/u/o/abc.png?w=480"},
		{name: "escaped slashes", url: "/images/og%2Fu%2Fo%2Fabc.png"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImageStore(t)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /images/{key...}", handlers.NewImageProxyHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), store).Serve)

			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.url, nil))

			assert.Equal(t, http.StatusNotFound, w.Code)
		})
	}
}

func pngOfWidth(t *testing.T, width int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, width, width/2))))
	return buf.Bytes()
}

func opaquePhotoPNG(t *testing.T, width int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, width*4/3))
	seed := uint32(7)
	for i := range img.Pix {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		img.Pix[i] = uint8(96 + seed%64)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}
