package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const seedImages = "../../../internal/seed/images"

func TestUnitEmbedStubVectors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		a, b    embedInput
		atLeast float32
		below   float32
	}{
		{name: "same photo is identical", a: imageInput(t, "chambray.jpg"), b: imageInput(t, "chambray.jpg"), atLeast: 0.999, below: 1.001},
		{name: "similar tops score high", a: imageInput(t, "cat-tee.jpg"), b: imageInput(t, "chambray.jpg"), atLeast: 0.70, below: 0.92},
		{name: "different photos score lower", a: imageInput(t, "white-tee.jpg"), b: imageInput(t, "boots.jpg"), atLeast: -1, below: 0.5},
		{name: "a table phrase looks like its photo", a: embedInput{Text: "task: search result | query: Brown boots"}, b: imageInput(t, "boots.jpg"), atLeast: 0.999, below: 1.001},
		{name: "unknown phrases look like nothing", a: embedInput{Text: "spaceship"}, b: imageInput(t, "boots.jpg"), atLeast: -0.01, below: 0.01},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := stub{images: seedImages}

			a, err := s.embed(tt.a, 256)
			require.NoError(t, err)
			again, err := s.embed(tt.a, 256)
			require.NoError(t, err)
			b, err := s.embed(tt.b, 256)
			require.NoError(t, err)

			require.Equal(t, a, again, "vectors are deterministic")
			require.Len(t, a, 256)
			score := dot(a, b)
			require.GreaterOrEqual(t, score, tt.atLeast)
			require.Less(t, score, tt.below)
		})
	}
}

func TestUnitEmbedStubHTTP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantDims   int
	}{
		{name: "embeds a png", body: `{"model":"m","dimensions":64,"input":[{"image":"` + base64.StdEncoding.EncodeToString(redPNG(t)) + `"}]}`, wantStatus: http.StatusOK, wantDims: 64},
		{name: "rejects missing dimensions", body: `{"model":"m","input":[{"text":"x"}]}`, wantStatus: http.StatusBadRequest},
		{name: "rejects a non-image", body: `{"model":"m","dimensions":8,"input":[{"image":"aGVsbG8="}]}`, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()

			stub{images: seedImages}.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/embed", strings.NewReader(tt.body)))

			require.Equal(t, tt.wantStatus, w.Code)
			if tt.wantStatus != http.StatusOK {
				return
			}
			var out embedResponse
			require.NoError(t, json.NewDecoder(w.Body).Decode(&out))
			require.Len(t, out.Embeddings, 1)
			require.Len(t, out.Embeddings[0], tt.wantDims)
		})
	}
}

func imageInput(t *testing.T, name string) embedInput {
	t.Helper()
	data, err := os.ReadFile(seedImages + "/" + name)
	require.NoError(t, err)
	return embedInput{Image: base64.StdEncoding.EncodeToString(data)}
}

func redPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := range 16 {
		for y := range 16 {
			img.Set(x, y, color.RGBA{R: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func dot(a, b []float32) float32 {
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}
