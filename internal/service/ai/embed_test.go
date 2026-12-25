package ai

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitEmbedClient(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		status    int
		vector    []float32
		text      bool
		wantInput embedInput
		want      []float32
		wantErr   string
	}{
		{
			name:      "image request truncates and renormalises",
			status:    http.StatusOK,
			vector:    []float32{3, 4, 12},
			wantInput: embedInput{Image: "aW1n"},
			want:      []float32{0.6, 0.8},
		},
		{
			name:      "text request uses the query prefix",
			status:    http.StatusOK,
			text:      true,
			vector:    []float32{0, 2},
			wantInput: embedInput{Text: "task: search result | query: cosy knit"},
			want:      []float32{0, 1},
		},
		{
			name:      "short vector is an error",
			status:    http.StatusOK,
			vector:    []float32{1},
			wantInput: embedInput{Image: "aW1n"},
			wantErr:   "expected one vector of at least 2 dims",
		},
		{
			name:      "non-200 is an error",
			status:    http.StatusBadGateway,
			wantInput: embedInput{Image: "aW1n"},
			wantErr:   "unexpected status 502",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/api/embed", r.URL.Path)
				assert.Equal(t, http.MethodPost, r.Method)
				var req embedRequest
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
				assert.Equal(t, embedRequest{Model: "embeddinggemma-2:440m", Input: []embedInput{tt.wantInput}, Dimensions: 2}, req)
				w.WriteHeader(tt.status)
				_ = json.NewEncoder(w).Encode(embedResponse{Embeddings: [][]float32{tt.vector}})
			}))
			t.Cleanup(srv.Close)
			client := NewEmbedClient(NewEmbedClientInput{BaseURL: srv.URL, Model: "embeddinggemma-2:440m", Dims: 2})

			var got []float32
			var err error
			if tt.text {
				got, err = client.EmbedText(t.Context(), "cosy knit")
			} else {
				got, err = client.EmbedImage(t.Context(), []byte("img"))
			}

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.ErrorContains(t, err, "failed to embed")
				return
			}
			require.NoError(t, err)
			require.InDeltaSlice(t, tt.want, got, 1e-6)
		})
	}
}

func TestUnitNormalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      []float32
		wantErr bool
	}{
		{name: "already unit", in: []float32{1, 0, 0}},
		{name: "truncated prefix", in: []float32{0.2, 0.1, 0.4, 0.3}},
		{name: "negative values", in: []float32{-1, 2, -2}},
		{name: "zero vector", in: []float32{0, 0}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := Normalize(tt.in)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			var sum float64
			for _, v := range got {
				sum += float64(v) * float64(v)
			}
			require.InDelta(t, 1, math.Sqrt(sum), 1e-6, fmt.Sprintf("%v", got))
		})
	}
}
