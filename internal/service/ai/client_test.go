package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitAIClientFailureLogs(t *testing.T) {
	t.Parallel()

	longReply := strings.Repeat("é", 2048) + "not-in-log"
	tests := []struct {
		name       string
		status     int
		reply      string
		envelope   string
		nameOutfit bool
		wantMsg    string
		wantStatus float64
		wantKind   string
		wantReply  string
		wantLogs   int
	}{
		{name: "provider error", status: http.StatusForbidden, wantMsg: "ai completion failed", wantStatus: 403, wantKind: "http", wantLogs: 1},
		{name: "invalid envelope", envelope: "private provider error body", wantMsg: "ai completion failed", wantKind: "sdk", wantLogs: 1},
		{name: "null completion", envelope: "null", nameOutfit: true, wantMsg: "ai reply rejected", wantKind: "no_choices", wantLogs: 2},
		{name: "empty choices", envelope: `{"choices":[]}`, nameOutfit: true, wantMsg: "ai reply rejected", wantKind: "no_choices", wantLogs: 2},
		{name: "invalid JSON", reply: longReply, wantMsg: "ai reply rejected", wantKind: "unparsable_reply", wantLogs: 2},
		{name: "valid JSON missing a name", reply: `{"name":""}`, nameOutfit: true, wantMsg: "ai reply rejected", wantKind: "unparsable_reply", wantReply: `{"name":""}`, wantLogs: 2},
		{name: "valid reply", reply: `{"score": 7, "feedback":"Good outfit"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _ := newTestAIClient(t, func(w http.ResponseWriter, _ *http.Request) {
				if tt.status != 0 {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.status)
					_, _ = io.WriteString(w, `{"error":{"message":"private provider error body"}}`)
					return
				}
				if tt.envelope != "" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, tt.envelope)
					return
				}
				encodeChatResponse(t, w, tt.reply)
			})
			var logs bytes.Buffer
			client.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			items := []ItemSummary{{Name: "private prompt input"}}
			if tt.nameOutfit {
				_, err := client.NameOutfit(t.Context(), NameOutfitInput{Items: []OutfitNameItem{{Name: "private prompt input"}}})
				require.ErrorIs(t, err, ErrUnparsableResponse)
			} else {
				result, err := client.RateOutfit(t.Context(), RateOutfitInput{Items: items})
				switch {
				case tt.status != 0 || tt.wantKind == "sdk":
					require.Error(t, err)
					assert.NotContains(t, err.Error(), "private provider error body")
				case tt.wantKind == "unparsable_reply":
					require.ErrorIs(t, err, ErrUnparsableResponse)
				default:
					require.NoError(t, err)
					assert.Equal(t, 7, result.Score)
				}
			}

			assert.NotContains(t, logs.String(), "private prompt input")
			assert.NotContains(t, logs.String(), "private provider error body")
			decoder := json.NewDecoder(&logs)
			for range tt.wantLogs {
				var entry map[string]any
				require.NoError(t, decoder.Decode(&entry))
				assert.Equal(t, "WARN", entry["level"])
				assert.Equal(t, tt.wantMsg, entry["msg"])
				assert.Equal(t, "test-text", entry["model"])
				assert.Equal(t, tt.wantKind, entry["kind"])
				if tt.wantStatus != 0 {
					assert.Equal(t, tt.wantStatus, entry["status"])
				}
				if tt.wantKind != "unparsable_reply" {
					assert.Contains(t, entry, "elapsed_ms")
					assert.NotContains(t, entry, "reply")
				} else if tt.wantReply == "" {
					assert.NotContains(t, entry, "reply")
				} else {
					assert.Equal(t, tt.wantReply, entry["reply"])
				}
			}
			assert.False(t, decoder.More(), "unexpected extra log entries")
		})
	}
}

func TestUnitAIClientSchemaRejectionLogs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, reply, model string
		warnings           int
		call               func(*testing.T, *AIClient)
	}{
		{"trip", `{"days":false}`, "test-text", 1, func(t *testing.T, c *AIClient) {
			_, err := c.SuggestTrip(t.Context(), SuggestTripInput{})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"purchase", `{"verdict":""}`, "test-text", 2, func(t *testing.T, c *AIClient) {
			_, err := c.CheckPurchase(t.Context(), PurchaseInput{})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"fit invalid type", `{"level":"bad"}`, "test-vision", 2, func(t *testing.T, c *AIClient) {
			_, err := c.CheckFit(t.Context(), CheckFitInput{})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"fit invalid level", `{"level":0}`, "test-vision", 2, func(t *testing.T, c *AIClient) {
			_, err := c.CheckFit(t.Context(), CheckFitInput{})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"fit rules", `{"rules":false}`, "test-text", 1, func(t *testing.T, c *AIClient) {
			_, err := c.SuggestFitRules(t.Context(), SuggestFitRulesInput{})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"image fallback", `{"tags":false}`, "test-vision", 1, func(t *testing.T, c *AIClient) {
			got, err := c.AnalyzeImage(t.Context(), "aW1hZ2U=")
			require.NoError(t, err)
			assert.Equal(t, "Unable to analyze", got.Description)
		}},
		{"style malformed array", `{"matching_items":false}`, "test-text", 1, func(t *testing.T, c *AIClient) {
			_, err := c.FindStyleMatches(t.Context(), StyleMatchInput{MaxItems: 1})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"style missing array", `{}`, "test-text", 1, func(t *testing.T, c *AIClient) {
			_, err := c.FindStyleMatches(t.Context(), StyleMatchInput{MaxItems: 1})
			require.ErrorIs(t, err, ErrUnparsableResponse)
		}},
		{"outfit salvage", `{"items":[{"id":"7fb44940-7da1-4f67-ab63-547b124c79c7"}],"name":false}`, "test-text", 1, func(t *testing.T, c *AIClient) {
			got, err := c.SuggestOutfit(t.Context(), SuggestOutfitInput{})
			require.NoError(t, err)
			require.Len(t, got.Items, 1)
			assert.Equal(t, "7fb44940-7da1-4f67-ab63-547b124c79c7", got.Items[0].ID)
		}},
		{"product fallback", `{"materials":false}`, "test-text", 1, func(t *testing.T, c *AIClient) {
			got, err := c.ExtractProduct(t.Context(), "private page content")
			require.NoError(t, err)
			assert.Equal(t, ProductExtract{}, got)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, _ *http.Request) {
				encodeChatResponse(t, w, tt.reply)
			})
			var logs bytes.Buffer
			client.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			tt.call(t, client)

			decoder := json.NewDecoder(&logs)
			for range tt.warnings {
				var entry map[string]any
				require.NoError(t, decoder.Decode(&entry), "missing rejection warning")
				assert.Equal(t, "WARN", entry["level"])
				assert.Equal(t, "ai reply rejected", entry["msg"])
				assert.Equal(t, tt.model, entry["model"])
				assert.Equal(t, tt.reply, entry["reply"])
			}
			assert.False(t, decoder.More(), "unexpected extra log entries")
		})
	}
}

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

	got, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: []string{"casual"}, Items: items})
	require.NoError(t, err)
	assert.Equal(t, response, got)
}

func TestSuggestOutfit_PromptWeather(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		weather     string
		wantInclude bool
	}{
		{name: "includes weather when known", weather: "London: Rain, 7–10°C, 45% chance of rain", wantInclude: true},
		{name: "omits weather section when unknown", weather: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var prompt string
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				prompt = string(body)
				encodeChatResponse(t, w, `{"items":[]}`)
			})

			_, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: []string{"casual"}, Weather: tt.weather})
			require.NoError(t, err)

			if tt.wantInclude {
				assert.Contains(t, prompt, "TODAY'S WEATHER: London: Rain, 7–10°C, 45% chance of rain")
			} else {
				assert.NotContains(t, prompt, "WEATHER")
			}
		})
	}
}

func TestUnitSuggestOutfit_PromptOutdoorLayers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		item    ItemSummary
		want    []string
		notWant []string
	}{
		{
			name: "marks outdoor layers as optional",
			item: ItemSummary{ID: "1", Name: "Parka", Category: "Outerwear", Color: "Green", OutdoorLayer: true},
			want: []string{"Parka (Outerwear, Green) [outdoor layer]", "Items marked [outdoor layer] are optional", "The 3-5 item count excludes outdoor layers"},
		},
		{
			name:    "core items stay unmarked",
			item:    ItemSummary{ID: "1", Name: "Tee", Category: "Tops", Color: "White"},
			want:    []string{"Tee (Tops, White)\\n"},
			notWant: []string{"Tee (Tops, White) [outdoor layer]"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var prompt string
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				prompt = string(body)
				encodeChatResponse(t, w, `{"items":[]}`)
			})

			_, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Items: []ItemSummary{tt.item}})
			require.NoError(t, err)
			for _, s := range tt.want {
				assert.Contains(t, prompt, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, prompt, s)
			}
		})
	}
}

func TestUnitSuggestOutfit_PromptTags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tags []string
		want string
	}{
		{name: "joins every tag", tags: []string{"work", "rainy"}, want: `for \"work, rainy\"`},
		{name: "defaults to casual", tags: nil, want: `for \"casual\"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var prompt string
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				prompt = string(body)
				encodeChatResponse(t, w, `{"items":[]}`)
			})

			_, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: tt.tags})
			require.NoError(t, err)
			assert.Contains(t, prompt, tt.want)
		})
	}
}

func TestUnitSuggestOutfit_PromptKeep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   SuggestOutfitInput
		want    []string
		notWant []string
	}{
		{
			name:  "lists kept items and asks only for what is missing",
			input: SuggestOutfitInput{Keep: []ItemSummary{{ID: "k1", Name: "Oxford Shirt", Category: "Tops", Color: "Blue"}}},
			want: []string{
				"ALREADY IN THE OUTFIT (keep these, do not repeat them):\\n- ID k1: Oxford Shirt (Tops",
				"Only add what is missing",
				"The finished outfit (kept items plus yours) must include at least one Top, one Bottom (an item marked [suit] counts as the Bottom), one pair of Shoes",
				"Add at most 3 items",
			},
			notWant: []string{"Pick 3-5 items total"},
		},
		{
			name:    "scopes to one category",
			input:   SuggestOutfitInput{Category: "Shoes", Keep: []ItemSummary{{ID: "k1", Name: "Oxford Shirt", Category: "Tops"}}},
			want:    []string{`Return exactly one item, from category \"Shoes\"`, "ALREADY IN THE OUTFIT"},
			notWant: []string{"Pick 3-5 items total", "Add at most 3 items"},
		},
		{
			name:    "scopes to an outdoor layer",
			input:   SuggestOutfitInput{Category: OutdoorCategory},
			want:    []string{"Return one item marked [outdoor layer] that is not in Accessories"},
			notWant: []string{"Pick 3-5 items total"},
		},
		{
			name:    "scopes to a single outdoor accessory",
			input:   SuggestOutfitInput{Category: OutdoorAccessoriesCategory},
			want:    []string{"Return one Accessories item marked [outdoor layer]"},
			notWant: []string{"Pick 3-5 items total"},
		},
		{
			name:    "no keep and no category leaves the prompt unchanged",
			input:   SuggestOutfitInput{},
			want:    []string{"Pick 3-5 items total", "MUST include at least one Top, one Bottom (an item marked [suit] counts as the Bottom), one pair of Shoes", "The 3-5 item count excludes outdoor layers"},
			notWant: []string{"ALREADY IN THE OUTFIT", "Only add what is missing", "Return exactly one item", "Add at most 3 items"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var prompt string
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				prompt = string(body)
				encodeChatResponse(t, w, `{"items":[]}`)
			})

			_, err := aiClient.SuggestOutfit(t.Context(), tt.input)
			require.NoError(t, err)
			for _, s := range tt.want {
				assert.Contains(t, prompt, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, prompt, s)
			}
		})
	}
}

func TestSuggestOutfit_CodeFencedResponse(t *testing.T) {
	t.Parallel()

	fenced := "```json\n{\"items\":[{\"id\":\"a\",\"name\":\"Tee\",\"category\":\"Tops\",\"reason\":\"Cool\"}],\"reasoning\":\"Simple\"}\n```"

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodeChatResponse(t, w, fenced)
	})

	got, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: []string{"formal"}, Items: []ItemSummary{
		{ID: "a", Name: "Tee", Category: "Tops", Color: "White"},
	}})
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

	got, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: []string{"casual"}})
	require.NoError(t, err)
	assert.Empty(t, got.Items)
	assert.Equal(t, "No items to suggest from", got.Reasoning)
}

func TestSuggestOutfit_MalformedResponse(t *testing.T) {
	t.Parallel()

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodeChatResponse(t, w, "I can't help with that")
	})

	got, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: []string{"casual"}})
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

	_, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{Tags: []string{"casual"}})
	assert.Error(t, err)
}

func TestSuggestOutfit_CancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := aiClient.SuggestOutfit(ctx, SuggestOutfitInput{Tags: []string{"casual"}})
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

func TestUnitAnalyzeWardrobe_PromptIncludesItemDetails(t *testing.T) {
	t.Parallel()

	var prompt string
	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		prompt = string(body)
		encodeChatResponse(t, w, `{"summary":"ok"}`)
	})

	_, err := aiClient.AnalyzeWardrobe(t.Context(), []WardrobeItem{{
		Name: "Field Jacket", Category: "Outerwear", Color: "Olive", Size: "M", Wears: 2, OuterwearType: "Jacket",
		Materials: []string{"Cotton", "Nylon"}, Description: "Waxed cotton with a corduroy collar.",
	}})
	require.NoError(t, err)

	for _, s := range []string{
		"Field Jacket (category: Outerwear, colour: Olive, size: M, materials: Cotton, Nylon, type: Jacket, worn 2 times)",
		"Waxed cotton with a corduroy collar.",
		"WARDROBE SUMMARY:",
		"most worn: Field Jacket (2 wears)",
	} {
		assert.Contains(t, prompt, s)
	}
	assert.NotContains(t, prompt, "brand:")
}

func TestUnitSuggestOutfit_PromptUsesSchema(t *testing.T) {
	t.Parallel()

	var prompt string
	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		prompt = string(body)
		encodeChatResponse(t, w, `{"items":[]}`)
	})

	_, err := aiClient.SuggestOutfit(t.Context(), SuggestOutfitInput{})
	require.NoError(t, err)
	assert.Contains(t, prompt, "matching this schema")
	assert.Contains(t, prompt, `\"reasoning\"`)
	assert.NotContains(t, prompt, "JSON:{")
}

func TestUnitAnalyzeWardrobe(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		reply   string
		status  int
		want    WardrobeAnalysis
		wantErr error
	}{
		{
			name:  "code fenced json",
			reply: "```json\n{\"summary\":\"Solid basics.\",\"missing_items\":[\"Rain jacket\"],\"strengths\":[\"Denim\"],\"tips\":[\"Layer more\"]}\n```",
			want:  WardrobeAnalysis{Summary: "Solid basics.", MissingItems: []string{"Rain jacket"}, Strengths: []string{"Denim"}, Tips: []string{"Layer more"}},
		},
		{name: "prose is unparsable", reply: "I cannot help with that", wantErr: ErrUnparsableResponse},
		{name: "empty object is unparsable", reply: "{}", wantErr: ErrUnparsableResponse},
		{name: "api error", status: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var prompt string
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				prompt = body.Messages[len(body.Messages)-1].Content
				if tt.status != 0 {
					w.WriteHeader(tt.status)
					return
				}
				encodeChatResponse(t, w, tt.reply)
			})

			got, err := aiClient.AnalyzeWardrobe(t.Context(), []WardrobeItem{{Name: "Oxford Shirt", Category: "Tops", Color: "White", Brand: "Uniqlo", Wears: 3}})
			if tt.status != 0 {
				require.Error(t, err)
				return
			}
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Contains(t, prompt, "Oxford Shirt (category: Tops, colour: White, brand: Uniqlo, worn 3 times)")
		})
	}
}
