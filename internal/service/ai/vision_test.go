package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitVisionCareUnreadableDoesNotReturnGuesses(t *testing.T) {
	for _, tt := range []struct {
		name, reply string
		readable    bool
		tips        []string
		wantErr     bool
	}{
		{name: "unreadable", reply: `{"readable":false,"tips":["Bleach it"]}`},
		{name: "readable", reply: `{"readable":true,"tips":["Wash cold"]}`, readable: true, tips: []string{"Wash cold"}},
		{name: "missing flag", reply: `{"tips":["Wash cold"]}`, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Contains(t, string(body), `"model":"test-vision"`)
				assert.Contains(t, string(body), "Selected label")
				assert.Contains(t, string(body), "data:image/jpeg;base64,YQ==")
				encodeChatResponse(t, w, tt.reply)
			})
			got, err := client.ReadCareLabel(t.Context(), CareLabelInput{Item: CareItem{Name: "Coat"}, Photo: RatingPhoto{Label: "Selected label", ContentType: "image/jpeg", Base64: "YQ=="}})
			if tt.wantErr {
				require.ErrorIs(t, err, ErrUnparsableResponse)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, CareLabelResult{Readable: tt.readable, Tips: tt.tips}, got)
		})
	}
}

func TestUnitVisionBuyCheckOnlySendsAppearanceContext(t *testing.T) {
	client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.NotContains(t, string(body), "private size chart")
		assert.NotContains(t, string(body), "manufacturer material facts")
		assert.Contains(t, string(body), "Product cover")
		assert.Contains(t, string(body), "Wardrobe cover x1")
		encodeChatResponse(t, w, `{"similar_to":["x1"]}`)
	})
	got, err := client.ComparePurchasePhotos(t.Context(), PurchasePhotoInput{Product: PurchaseProduct{Title: "New coat", SizeChart: "private size chart", Materials: "manufacturer material facts"}, Candidates: []PurchaseItem{{ID: "x1", Name: "Old coat"}}, Photos: []RatingPhoto{{Label: "Product cover"}, {Label: "Wardrobe cover x1"}}})
	require.NoError(t, err)
	require.Equal(t, []string{"x1"}, got)
}

func TestUnitNameOutfitVisionProviderErrorsAreRedacted(t *testing.T) {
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
		assert.Equal(t, "test-vision", req.Model)
		var parts []struct{ Type, Text string }
		assert.NoError(t, json.Unmarshal(req.Messages[1].Content, &parts))
		if assert.Len(t, parts, 3) {
			assert.Equal(t, "Attached outfit photo", parts[1].Text)
			assert.Equal(t, "image_url", parts[2].Type)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"provider echoed private image bytes"}}`)
	})
	_, err := client.NameOutfit(t.Context(), NameOutfitInput{Items: []OutfitNameItem{{Name: "Coat"}}, Photos: []RatingPhoto{{Label: "Attached outfit photo", ContentType: "image/jpeg", Base64: "YQ=="}}})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private image bytes")
}
