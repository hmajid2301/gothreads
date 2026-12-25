package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

// EmbeddingGemma's documented retrieval-query prefix; documents (here, images) take none.
const embedQueryPrefix = "task: search result | query: "

type Embedder interface {
	EmbedImage(ctx context.Context, image []byte) ([]float32, error)
	EmbedText(ctx context.Context, query string) ([]float32, error)
}

type EmbedClient struct {
	baseURL    string
	model      string
	dims       int
	httpClient *http.Client
}

type NewEmbedClientInput struct {
	BaseURL string
	Model   string
	Dims    int
}

func NewEmbedClient(in NewEmbedClientInput) *EmbedClient {
	return &EmbedClient{
		baseURL:    in.BaseURL,
		model:      in.Model,
		dims:       in.Dims,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}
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
	Embeddings [][]float32 `json:"embeddings"`
}

func (c *EmbedClient) EmbedImage(ctx context.Context, image []byte) ([]float32, error) {
	vec, err := c.embed(ctx, embedInput{Image: base64.StdEncoding.EncodeToString(image)})
	if err != nil {
		return nil, fmt.Errorf("failed to embed image: %w", err)
	}
	return vec, nil
}

func (c *EmbedClient) EmbedText(ctx context.Context, query string) ([]float32, error) {
	vec, err := c.embed(ctx, embedInput{Text: fmt.Sprintf("%s%s", embedQueryPrefix, query)})
	if err != nil {
		return nil, fmt.Errorf("failed to embed text: %w", err)
	}
	return vec, nil
}

func (c *EmbedClient) embed(ctx context.Context, input embedInput) ([]float32, error) {
	body, err := json.Marshal(embedRequest{Model: c.model, Input: []embedInput{input}, Dimensions: c.dims})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal embed request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/embed", c.baseURL), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to build embed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call embed api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, fmt.Errorf("failed to call embed api: unexpected status %d", resp.StatusCode)
	}
	var out embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed to decode embed response: %w", err)
	}
	if len(out.Embeddings) != 1 || len(out.Embeddings[0]) < c.dims {
		return nil, fmt.Errorf("failed to read embedding: expected one vector of at least %d dims", c.dims)
	}
	return Normalize(out.Embeddings[0][:c.dims])
}

// Normalize scales a (possibly Matryoshka-truncated) vector to unit length so cosine is a dot product.
func Normalize(vec []float32) ([]float32, error) {
	var sum float64
	for _, v := range vec {
		sum += float64(v) * float64(v)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil, fmt.Errorf("failed to normalise embedding: zero or invalid vector")
	}
	norm := math.Sqrt(sum)
	out := make([]float32, len(vec))
	for i, v := range vec {
		out[i] = float32(float64(v) / norm)
	}
	return out, nil
}
