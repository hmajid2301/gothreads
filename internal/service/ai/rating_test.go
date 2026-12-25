package ai

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitRateOutfitRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		photos []RatingPhoto
		model  string
	}{
		{name: "text only", model: "test-text"},
		{name: "outfit and cover", model: "test-vision", photos: []RatingPhoto{
			{Label: "Outfit photo 1", ContentType: "image/jpeg", Base64: "YWJj"},
			{Label: "Cover of Red Coat", ContentType: "image/jpeg", Base64: "ZGVm"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model    string `json:"model"`
					Messages []struct {
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
				}
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&req)) || !assert.Len(t, req.Messages, 2) {
					return
				}
				assert.Equal(t, tc.model, req.Model)
				content := req.Messages[1].Content
				var prompt string
				if len(tc.photos) == 0 {
					assert.NoError(t, json.Unmarshal(content, &prompt))
				} else {
					var parts []struct {
						Type  string `json:"type"`
						Text  string `json:"text"`
						Image struct {
							URL string `json:"url"`
						} `json:"image_url"`
					}
					if !assert.NoError(t, json.Unmarshal(content, &parts)) || !assert.Len(t, parts, 3) {
						return
					}
					assert.Equal(t, "text", parts[0].Type)
					assert.Equal(t, "data:image/jpeg;base64,YWJj", parts[1].Image.URL)
					assert.Equal(t, "data:image/jpeg;base64,ZGVm", parts[2].Image.URL)
					prompt = parts[0].Text
					assert.Contains(t, prompt, "Outfit photo 1")
					assert.Contains(t, prompt, "Cover of Red Coat")
				}
				assert.Contains(t, prompt, "Red Coat (Outerwear, Red)")
				encodeChatResponse(t, w, `{"score":0,"feedback":"Try different shoes","strengths":["Warm"],"improvements":["Shoes"]}`)
			})

			rating, err := client.RateOutfit(t.Context(), RateOutfitInput{
				Items: []ItemSummary{{Name: "Red Coat", Category: "Outerwear", Color: "Red"}}, Photos: tc.photos,
			})

			require.NoError(t, err)
			assert.Equal(t, 0, rating.Score)
			assert.Equal(t, "Try different shoes", rating.Feedback)
		})
	}
}

func TestUnitRateOutfitPrompt(t *testing.T) {
	t.Parallel()

	items := []ItemSummary{
		{Name: "Navy Blazer", Category: "Outerwear", Color: "Navy"},
		{Name: "Rust Tee", Category: "Tops", Color: "Rust"},
		{Name: "Grey Chinos", Category: "Bottoms", Color: "Grey"},
	}
	tests := []struct {
		name    string
		photos  []RatingPhoto
		want    []string
		notWant []string
	}{
		{
			name:    "text only has refs but no rubric",
			want:    []string{"- #1 Navy Blazer (Outerwear, Navy)\n- #2 Rust Tee (Tops, Rust)\n- #3 Grey Chinos (Bottoms, Grey)\n"},
			notWant: []string{"COLOUR HARMONY", "no photo", `"harmony"`},
		},
		{
			name: "photos add the rubric, labels and no-photo lines",
			photos: []RatingPhoto{
				{Label: "#1 cover: Navy Blazer", ItemRef: 1},
				{Label: "#3 cover: Grey Chinos", ItemRef: 3},
				{Label: "Outfit photo 1"},
			},
			want: []string{
				"- #1 Navy Blazer (Outerwear, Navy)\n- #2 Rust Tee (Tops, Rust) — no photo\n- #3 Grey Chinos (Bottoms, Grey)\n",
				"COLOUR HARMONY", "Ignore neutrals", "split_complementary", "At most one loud colour", "at most 2 swap hints", "tends to",
				"\n1. #1 cover: Navy Blazer\n2. #3 cover: Grey Chinos\n3. Outfit photo 1", `"harmony"`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			prompt := rateOutfitRequestPrompt(RateOutfitInput{Items: items, Photos: tt.photos})

			for _, s := range tt.want {
				assert.Contains(t, prompt, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, prompt, s)
			}
		})
	}
}

func TestUnitRateOutfitRejectsIncompleteResult(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{`{}`, `{"feedback":"Try different shoes"}`, `{"score":"seven","feedback":"Try different shoes"}`, `{"score":2,"feedback":" "}`} {
		t.Run(reply, func(t *testing.T) {
			t.Parallel()
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, _ *http.Request) {
				encodeChatResponse(t, w, reply)
			})

			_, err := client.RateOutfit(t.Context(), RateOutfitInput{Items: []ItemSummary{{Name: "Red Coat"}}})

			require.ErrorIs(t, err, ErrUnparsableResponse)
		})
	}
}
