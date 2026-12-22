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
			Model       string  `json:"model"`
			Temperature float64 `json:"temperature"`
			Messages    []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "test-text", body.Model)
		assert.InDelta(t, nameOutfitTemperature, body.Temperature, 0.001)
		prompt = body.Messages[len(body.Messages)-1].Content
		encodeChatResponse(t, w, `{"name":"Rainy Commute","description":"Warm layers for a wet walk."}`)
	})

	got, err := client.NameOutfit(t.Context(), NameOutfitInput{Current: "Winter City Stroll", Items: []OutfitNameItem{
		{
			Name: "Corrib Overcoat", Category: "Outerwear", OuterwearType: "Coat", Color: "Navy", Brand: "DAKS",
			Materials: "80% wool, 20% cashmere", Seasons: []string{"autumn", "winter"}, OutdoorLayer: true,
			Description: "  Long   double-breasted coat. ",
		},
		{Name: "Moonphase Watch", Category: "Accessories", AccessoryType: "Watch", Color: "Silver"},
	}})
	require.NoError(t, err)
	assert.Equal(t, OutfitName{Name: "Rainy Commute", Description: "Warm layers for a wet walk."}, got)
	assert.Contains(t, prompt, "- Corrib Overcoat | category: Outerwear | type: Coat | colour: Navy | brand: DAKS | materials: 80% wool, 20% cashmere | seasons: autumn, winter | outdoor layer | description: Long double-breasted coat.\n")
	assert.Contains(t, prompt, "- Moonphase Watch | category: Accessories | type: Watch | colour: Silver\n")
	assert.Contains(t, prompt, "distinctive name")
	assert.Contains(t, prompt, "avoid vague words")
	assert.Contains(t, prompt, `currently called "Winter City Stroll"`)
}
