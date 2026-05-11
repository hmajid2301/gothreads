package ai

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStripDataURIPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"data uri prefix", "data:image/png;base64,abc123", "abc123"},
		{"no prefix", "abc123", "abc123"},
		{"empty string", "", ""},
		{"comma but no data prefix", "hello,world", "hello,world"},
		{"data uri jpeg", "data:image/jpeg;base64,/9j/4AAQ", "/9j/4AAQ"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, stripDataURIPrefix(tt.input))
		})
	}
}

func TestNewAIClient(t *testing.T) {
	t.Parallel()

	client := NewAIClient("http://localhost:11434/", "llava:7b", "llama3:8b", nil)
	assert.NotNil(t, client)
	assert.Equal(t, "llava:7b", client.visionModel)
	assert.Equal(t, "llama3:8b", client.textModel)
}

func TestNewAIClient_TrailingSlash(t *testing.T) {
	t.Parallel()

	client := NewAIClient("http://localhost:11434///", "llava:7b", "llama3:8b", nil)
	assert.NotNil(t, client)
}

func TestItemSummary_Fields(t *testing.T) {
	t.Parallel()

	item := ItemSummary{
		ID:       "abc-123",
		Name:     "Blue Shirt",
		Category: "Tops",
		Color:    "Blue",
		Brand:    "Uniqlo",
	}
	assert.Equal(t, "abc-123", item.ID)
	assert.Equal(t, "Blue Shirt", item.Name)
}

func TestAnalyzeResult_Fields(t *testing.T) {
	t.Parallel()

	result := AnalyzeResult{
		Name:        "Shirt",
		Description: "A shirt",
		Category:    "Tops",
		Color:       "Blue",
		Brand:       "Uniqlo",
		Tags:        []string{"casual"},
	}
	assert.Equal(t, "Shirt", result.Name)
	assert.Equal(t, []string{"casual"}, result.Tags)
}

func newTestAIClient(t *testing.T, handler http.HandlerFunc) (*AIClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := openai.NewClient(option.WithBaseURL(srv.URL+"/v1"), option.WithAPIKey("test"))
	return &AIClient{
		client:      client,
		visionModel: "test-vision",
		textModel:   "test-text",
		logger:      slog.Default(),
	}, srv
}

func encodeChatResponse(t *testing.T, w http.ResponseWriter, msg string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
		"id":     "chatcmpl-test",
		"object": "chat.completion",
		"model":  "test",
		"choices": []map[string]any{
			{
				"index": 0,
				"message": map[string]string{
					"role":    "assistant",
					"content": msg,
				},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     10,
			"completion_tokens": 20,
			"total_tokens":      30,
		},
	}))
}

func TestSuggestOutfit_Success(t *testing.T) {
	t.Parallel()

	response := OutfitSuggestion{
		Items: []SuggestedItem{
			{ID: "id-1", Name: "Blue Shirt", Category: "Tops", Reason: "Versatile"},
			{ID: "id-2", Name: "Jeans", Category: "Bottoms", Reason: "Classic"},
		},
		Reasoning: "A classic casual look",
	}
	raw, err := json.Marshal(response)
	require.NoError(t, err)

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodeChatResponse(t, w, string(raw))
	})

	items := []ItemSummary{
		{ID: "id-1", Name: "Blue Shirt", Category: "Tops", Color: "Blue"},
		{ID: "id-2", Name: "Jeans", Category: "Bottoms", Color: "Blue"},
	}

	got, err := aiClient.SuggestOutfit(context.Background(), "Casual", items)
	require.NoError(t, err)
	assert.Equal(t, response, got)
}

func TestSuggestOutfit_CodeFencedResponse(t *testing.T) {
	t.Parallel()

	fenced := "```json\n{\"items\":[{\"id\":\"a\",\"name\":\"Tee\",\"category\":\"Tops\",\"reason\":\"Cool\"}],\"reasoning\":\"Simple\"}\n```"

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodeChatResponse(t, w, fenced)
	})

	got, err := aiClient.SuggestOutfit(context.Background(), "Formal", []ItemSummary{
		{ID: "a", Name: "Tee", Category: "Tops", Color: "White"},
	})
	require.NoError(t, err)
	assert.Len(t, got.Items, 1)
	assert.Equal(t, "Tee", got.Items[0].Name)
	assert.Equal(t, "Simple", got.Reasoning)
}

func TestSuggestOutfit_EmptyWardrobe(t *testing.T) {
	t.Parallel()

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodeChatResponse(t, w, `{"reasoning": "No items to suggest from"}`)
	})

	got, err := aiClient.SuggestOutfit(context.Background(), "Casual", nil)
	require.NoError(t, err)
	assert.Empty(t, got.Items)
	assert.Equal(t, "No items to suggest from", got.Reasoning)
}

func TestSuggestOutfit_MalformedResponse(t *testing.T) {
	t.Parallel()

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodeChatResponse(t, w, "I can't help with that")
	})

	got, err := aiClient.SuggestOutfit(context.Background(), "Casual", []ItemSummary{})
	require.NoError(t, err)
	assert.Empty(t, got.Items)
}

func TestSuggestOutfit_ApiError(t *testing.T) {
	t.Parallel()

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		require.NoError(t, json.NewEncoder(w).Encode(map[string]string{"error": "model not found"}))
	})

	_, err := aiClient.SuggestOutfit(context.Background(), "Casual", []ItemSummary{})
	assert.Error(t, err)
}

func TestSuggestOutfit_CancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := aiClient.SuggestOutfit(ctx, "Casual", []ItemSummary{})
	assert.Error(t, err)
}

func TestOutfitSuggestion_Fields(t *testing.T) {
	t.Parallel()

	s := OutfitSuggestion{
		Items:     []SuggestedItem{{ID: "1", Name: "A", Category: "Tops", Reason: "r"}},
		Reasoning: "test",
	}
	assert.Equal(t, "test", s.Reasoning)
	assert.Len(t, s.Items, 1)
}

func TestSuggestedItem_Fields(t *testing.T) {
	t.Parallel()

	item := SuggestedItem{ID: "abc", Name: "Shirt", Category: "Tops", Reason: "Looks great"}
	assert.Equal(t, "abc", item.ID)
	assert.Equal(t, "Shirt", item.Name)
	assert.Equal(t, "Tops", item.Category)
	assert.Equal(t, "Looks great", item.Reason)
}
