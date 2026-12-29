// Command embedstub fakes Ollama's /api/embed for the visual search e2e tests.
// Image vectors are an 8x8 grid of mean RGB colours, so the same or similar photos score high.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "golang.org/x/image/webp"
)

const (
	gridSize    = 8
	queryPrefix = "task: search result | query: "
)

// Phrases the e2e tests type into the palette, mapped to the seed photo they should look like.
var phrases = map[string]string{
	"white t-shirt":    "white-tee.jpg",
	"brown boots":      "boots.jpg",
	"denim shirt":      "chambray.jpg",
	"cosy autumn knit": "cardigan.jpg",
}

type embedInput struct {
	Image string `json:"image,omitempty"`
	Text  string `json:"text,omitempty"`
}

type embedRequest struct {
	Model      string       `json:"model"`
	Input      []embedInput `json:"input"`
	Dimensions int          `json:"dimensions"`
}

type embedResponse struct {
	Model      string      `json:"model"`
	Embeddings [][]float32 `json:"embeddings"`
}

type stub struct {
	images string
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8102", "listen address")
	images := flag.String("images", "internal/seed/images", "directory with the seed photos used by the text table")
	flag.Parse()

	mux := http.NewServeMux()
	mux.Handle("POST /api/embed", stub{images: *images})
	mux.HandleFunc("POST /api/remove", removeLightBackground)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	slog.Info("embed stub listening", "addr", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("failed to serve embed stub", "error", err)
		os.Exit(1)
	}
}

func removeLightBackground(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing image", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	photo, _, err := image.Decode(file)
	if err != nil {
		http.Error(w, "bad image", http.StatusBadRequest)
		return
	}
	b := photo.Bounds()
	// Only light product shots get cut out; other photos fail like an unavailable rembg, so uploads keep them as taken.
	for _, p := range []image.Point{b.Min, {b.Max.X - 1, b.Min.Y}, {b.Min.X, b.Max.Y - 1}, {b.Max.X - 1, b.Max.Y - 1}} {
		if !lightPixel(photo.At(p.X, p.Y)) {
			http.Error(w, "no light background", http.StatusUnprocessableEntity)
			return
		}
	}
	cutout := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px := photo.At(x, y)
			if !lightPixel(px) {
				cutout.Set(x, y, px)
			}
		}
	}
	w.Header().Set("Content-Type", "image/png")
	_ = png.Encode(w, cutout)
}

func lightPixel(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return min(r, g, b) >= 0xf600
}

func (s stub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req embedRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Dimensions <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	out := embedResponse{Model: req.Model}
	for _, in := range req.Input {
		vec, err := s.embed(in, req.Dimensions)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out.Embeddings = append(out.Embeddings, vec)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s stub) embed(in embedInput, dims int) ([]float32, error) {
	if in.Image != "" {
		data, err := base64.StdEncoding.DecodeString(in.Image)
		if err != nil {
			return nil, fmt.Errorf("failed to decode image base64: %w", err)
		}
		return imageVector(data, dims)
	}
	phrase := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(in.Text, queryPrefix)))
	if file, ok := phrases[phrase]; ok {
		data, err := os.ReadFile(filepath.Join(s.images, file))
		if err != nil {
			return nil, fmt.Errorf("failed to read phrase image: %w", err)
		}
		return imageVector(data, dims)
	}
	vec := make([]float32, dims)
	vec[len(vec)-1] = 1
	return vec, nil
}

// imageVector centres each grid cell's mean RGB on mid-grey, so light and dark photos point apart.
func imageVector(data []byte, dims int) ([]float32, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}
	b := img.Bounds()
	if b.Dx() < gridSize || b.Dy() < gridSize {
		return nil, fmt.Errorf("failed to grid image: %dx%d is too small", b.Dx(), b.Dy())
	}
	raw := make([]float64, 0, gridSize*gridSize*3)
	for gy := range gridSize {
		for gx := range gridSize {
			var sum [3]float64
			var n float64
			for y := b.Min.Y + gy*b.Dy()/gridSize; y < b.Min.Y+(gy+1)*b.Dy()/gridSize; y++ {
				for x := b.Min.X + gx*b.Dx()/gridSize; x < b.Min.X+(gx+1)*b.Dx()/gridSize; x++ {
					r, g, bl, a := img.At(x, y).RGBA()
					// Composite transparent pixels over white, like a background-removed cover on the page.
					white := float64(0xffff - a)
					sum[0] += (float64(r) + white) / 0xffff
					sum[1] += (float64(g) + white) / 0xffff
					sum[2] += (float64(bl) + white) / 0xffff
					n++
				}
			}
			raw = append(raw, sum[0]/n-0.5, sum[1]/n-0.5, sum[2]/n-0.5)
		}
	}
	vec := make([]float32, dims)
	var norm float64
	for i := range min(dims, len(raw)) {
		vec[i] = float32(raw[i])
		norm += raw[i] * raw[i]
	}
	if norm == 0 {
		vec[0] = 1
		return vec, nil
	}
	norm = math.Sqrt(norm)
	for i := range vec {
		vec[i] = float32(float64(vec[i]) / norm)
	}
	return vec, nil
}
