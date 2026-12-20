package ai

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitParseOutfitName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    OutfitName
		wantErr error
	}{
		{name: "plain json", input: `{"name":"Rainy Commute","description":"Warm layers for a wet walk."}`, want: OutfitName{Name: "Rainy Commute", Description: "Warm layers for a wet walk."}},
		{name: "code fenced with prose", input: "```json\nSure! {\"name\": \"  Soft   Sunday \", \"description\": \"\"}\n```", want: OutfitName{Name: "Soft Sunday"}},
		{name: "strips quotes", input: `{"name":"\"Office Ready\""}`, want: OutfitName{Name: "Office Ready"}},
		{
			name:  "long names are cut at a word",
			input: `{"name":"The Very Long And Rather Wordy Autumn Weekend Walking Look"}`,
			want:  OutfitName{Name: "The Very Long And Rather Wordy Autumn"},
		},
		{name: "empty name", input: `{"name":""}`, wantErr: ErrUnparsableResponse},
		{name: "not json", input: "Rainy Commute", wantErr: ErrUnparsableResponse},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseOutfitName(tt.input)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.LessOrEqual(t, len(got.Name), maxOutfitNameLen)
		})
	}
}

func TestUnitNameOutfit_PromptAndResult(t *testing.T) {
	t.Parallel()

	var prompt string
	client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "test-text", body.Model)
		prompt = body.Messages[len(body.Messages)-1].Content
		encodeChatResponse(t, w, `{"name":"Rainy Commute","description":"Warm layers for a wet walk."}`)
	})

	got, err := client.NameOutfit(t.Context(), NameOutfitInput{Items: []ItemSummary{
		{Name: "Corrib Overcoat", Category: "Outerwear", Color: "Navy"},
		{Name: "Heritage Jeans", Category: "Bottoms", Color: "Indigo"},
	}})
	require.NoError(t, err)
	assert.Equal(t, OutfitName{Name: "Rainy Commute", Description: "Warm layers for a wet walk."}, got)
	assert.Contains(t, prompt, "- Corrib Overcoat (Outerwear, Navy)")
	assert.Contains(t, prompt, "- Heritage Jeans (Bottoms, Indigo)")
	assert.Contains(t, prompt, "no brand names")
}
