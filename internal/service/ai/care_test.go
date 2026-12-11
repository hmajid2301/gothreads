package ai

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitParseCareTips(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    []string
		wantErr error
	}{
		{name: "plain json", input: `{"tips":["Brush when dry","Avoid rain"]}`, want: []string{"Brush when dry", "Avoid rain"}},
		{name: "code fenced with prose", input: "```json\nHere: {\"tips\": [\"  Wool   cycle \", \"\"]}\n```", want: []string{"Wool cycle"}},
		{name: "caps at four", input: `{"tips":["a","b","c","d","e"]}`, want: []string{"a", "b", "c", "d"}},
		{name: "no tips", input: `{"tips":[]}`, wantErr: ErrUnparsableResponse},
		{name: "not json", input: "brush it", wantErr: ErrUnparsableResponse},
		{name: "broken json", input: `{"tips": [}`, wantErr: ErrUnparsableResponse},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseCareTips(tt.input)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitSuggestCare_PromptAndResult(t *testing.T) {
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
		encodeChatResponse(t, w, `{"tips":["Brush when dry"]}`)
	})

	got, err := client.SuggestCare(t.Context(), CareItem{Name: "Alnö", Category: "Shoes", Materials: []string{"Outer: Suede", "Lining: Leather"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"Brush when dry"}, got)
	assert.Contains(t, prompt, "Name: Alnö")
	assert.Contains(t, prompt, "Category: Shoes")
	assert.Contains(t, prompt, "Materials: Outer: Suede, Lining: Leather")
}
