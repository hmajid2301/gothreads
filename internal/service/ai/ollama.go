package ai

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
)

type OllamaClient struct {
	client      *api.Client
	visionModel string
	textModel   string
	logger      *slog.Logger
}

func NewOllamaClient(baseURL, visionModel, textModel string, logger *slog.Logger) *OllamaClient {
	baseURL = strings.TrimRight(baseURL, "/")
	u, _ := url.Parse(baseURL)

	return &OllamaClient{
		client:      api.NewClient(u, &http.Client{Timeout: 10 * time.Minute}),
		visionModel: visionModel,
		textModel:   textModel,
		logger:      logger,
	}
}

type ItemSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Color    string `json:"color"`
	Brand    string `json:"brand"`
}

type StyleMatchResult struct {
	MatchingItems []MatchedItem `json:"matching_items"`
}

type MatchedItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Score  int    `json:"score"`
}

type AnalyzeResult struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Color       string   `json:"color"`
	Brand       string   `json:"brand"`
	Tags        []string `json:"tags"`
}

const analyzeImagePrompt = `Look at this clothing item. Tell me:

1. What type is it? (Tops, Bottoms, Outerwear, Shoes, or Accessories)
2. What color is it?
3. Read any text on labels or tags - what brand name do you see?
4. Give a SHORT name (2-5 words, e.g. "Blue Denim Jeans", "White Cotton T-Shirt")
5. Give a DETAILED description (1-3 sentences covering fit, material, style, notable features)
6. List 3-5 style tags

Respond ONLY with JSON:
{"name": "Beige Cable-Knit Sweater", "description": "A warm cable-knit sweater...", "category": "Tops", "color": "Beige", "brand": "MR MARVIS", "tags": ["casual", "knitwear", "warm"]}

If no brand text visible, use "brand": ""`

func (c *OllamaClient) AnalyzeImage(ctx context.Context, imageBase64 string) (AnalyzeResult, error) {
	imageBase64 = stripDataURIPrefix(imageBase64)

	imgData, err := base64.StdEncoding.DecodeString(imageBase64)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("decode base64 image: %w", err)
	}

	stream := false
	req := &api.ChatRequest{
		Model: c.visionModel,
		Messages: []api.Message{
			{Role: "system", Content: "You are a helpful fashion consultant and wardrobe assistant."},
			{Role: "user", Content: analyzeImagePrompt, Images: []api.ImageData{imgData}},
		},
		Stream: &stream,
	}

	var responseText string
	err = c.client.Chat(ctx, req, func(resp api.ChatResponse) error {
		responseText += resp.Message.Content
		return nil
	})
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("failed to ollama chat: %w", err)
	}

	c.logger.DebugContext(ctx, "ollama raw response", "model", c.visionModel, "response", responseText)

	result := parseAnalyzeResult(responseText)
	c.logger.DebugContext(ctx, "ollama parsed result", "name", result.Name, "category", result.Category, "color", result.Color, "brand", result.Brand, "tags", result.Tags)

	return result, nil
}

func (c *OllamaClient) FindStyleMatches(ctx context.Context, baseItem ItemSummary, allItems []ItemSummary, maxItems int) (StyleMatchResult, error) {
	var candidates string
	for _, item := range allItems {
		candidates += fmt.Sprintf("- ID %s: %s (%s, %s)\n", item.ID, item.Name, item.Category, item.Color)
	}

	prompt := fmt.Sprintf(`I have this clothing item:
%s (%s, %s)

Find the top %d items from this wardrobe that would match well:
%s
Consider color coordination, style compatibility, formality level, and seasonal appropriateness.

For each matching item, give a score (0-100) and explain why it matches.

Respond ONLY with JSON:
{"matching_items": [{"id": "...", "name": "...", "reason": "...", "score": 85}]}`, baseItem.Name, baseItem.Category, baseItem.Color, maxItems, candidates)

	stream := false
	req := &api.ChatRequest{
		Model: c.textModel,
		Messages: []api.Message{
			{Role: "system", Content: "You are a helpful fashion consultant and wardrobe assistant."},
			{Role: "user", Content: prompt},
		},
		Stream: &stream,
	}

	var responseText string
	err := c.client.Chat(ctx, req, func(resp api.ChatResponse) error {
		responseText += resp.Message.Content
		return nil
	})
	if err != nil {
		return StyleMatchResult{}, fmt.Errorf("failed to ollama chat: %w", err)
	}

	c.logger.DebugContext(ctx, "ollama style match raw response", "model", c.textModel, "response", responseText)

	result := parseStyleMatchResult(responseText)
	c.logger.DebugContext(ctx, "ollama style match parsed", "count", len(result.MatchingItems))

	return result, nil
}

func (c *OllamaClient) IsAvailable(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.client.Heartbeat(ctx) == nil
}

func stripDataURIPrefix(s string) string {
	if idx := strings.Index(s, ","); idx != -1 && strings.HasPrefix(s, "data:") {
		return s[idx+1:]
	}
	return s
}
