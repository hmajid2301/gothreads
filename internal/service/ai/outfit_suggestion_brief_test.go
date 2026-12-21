package ai

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitSuggestOutfitDropsBriefEchoFromOutfitFields(t *testing.T) {
	for _, tt := range []struct {
		name, brief, reply, wantName, wantDescription string
	}{
		{
			name: "both fields echo the brief", brief: "Rainy work dinner",
			reply: `{"name":"Rainy work dinner","description":"For a RAINY  WORK DINNER.","items":[{"id":"shirt"}]}`,
		},
		{
			name: "keeps unrelated fields", brief: "Rainy work dinner",
			reply:    `{"name":"Evening Layers","description":"Rainy work dinner","items":[{"id":"shirt"}]}`,
			wantName: "Evening Layers",
		},
		{
			name:     "no brief keeps the original response",
			reply:    `{"name":"Evening Layers","description":"Soft layers for dinner.","items":[{"id":"shirt"}]}`,
			wantName: "Evening Layers", wantDescription: "Soft layers for dinner.",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, _ *http.Request) {
				encodeChatResponse(t, w, tt.reply)
			})

			result, err := client.SuggestOutfit(t.Context(), SuggestOutfitInput{Brief: tt.brief})

			require.NoError(t, err)
			assert.Equal(t, tt.wantName, result.Name)
			assert.Equal(t, tt.wantDescription, result.Description)
			require.Len(t, result.Items, 1)
			assert.Equal(t, "shirt", result.Items[0].ID)
		})
	}
}

func TestUnitSuggestOutfitSavedLookComposition(t *testing.T) {
	for _, tt := range []struct {
		name, category string
		wantReuse      bool
	}{
		{name: "full look may repeat a dress and shoes", wantReuse: true},
		{name: "single slot cannot reuse the whole look", category: "Shoes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct{ Messages []struct{ Content string } }
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&request)) || !assert.Len(t, request.Messages, 2) {
					return
				}
				prompt := request.Messages[1].Content
				if tt.wantReuse {
					assert.Contains(t, prompt, "a dress and shoes without a separate top and bottom")
					assert.Contains(t, prompt, "For new or remixed looks:\n- Pick 3-5 items total")
				} else {
					assert.NotContains(t, prompt, "SAVED LOOKS")
					assert.Contains(t, prompt, `Return exactly one item, from category "Shoes"`)
				}
				encodeChatResponse(t, w, `{"items":[{"id":"loafers"}]}`)
			})

			_, err := client.SuggestOutfit(t.Context(), SuggestOutfitInput{
				Category: tt.category,
				Items: []ItemSummary{
					{ID: "dress", Name: "Linen dress", Category: "Dresses"},
					{ID: "loafers", Name: "Loafers", Category: "Shoes"},
				},
				SavedLooks: []SavedLook{{Name: "Dinner", ItemIDs: []string{"dress", "loafers"}}},
			})
			require.NoError(t, err)
		})
	}
}

func TestUnitSuggestOutfitSeasonAndSavedLooks(t *testing.T) {
	client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(body), "CURRENT SEASON: winter")
		assert.Contains(t, string(body), "[season: all year]")
		assert.Contains(t, string(body), "[season: summer]")
		assert.Contains(t, string(body), "Brunch Layers")
		assert.Contains(t, string(body), "Repeat a saved combination if it fits")
		assert.NotContains(t, string(body), "/images/chambray.jpg")
		encodeChatResponse(t, w, `{"items":[{"id":"shirt"}]}`)
	})

	result, err := client.SuggestOutfit(t.Context(), SuggestOutfitInput{
		CurrentSeason: "winter",
		Items:         []ItemSummary{{ID: "shirt", Name: "Chambray", ImageURL: "/images/chambray.jpg"}, {ID: "shorts", Seasons: []string{"summer"}}},
		SavedLooks:    []SavedLook{{Name: "Brunch Layers", ItemIDs: []string{"shirt"}}},
	})

	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	assert.Equal(t, "shirt", result.Items[0].ID)
}

func TestUnitSuggestOutfitBrief(t *testing.T) {
	const brief = "Rainy work dinner; keep it smart casual."
	for _, tt := range []struct {
		name, input string
		want        bool
	}{
		{name: "provided", input: brief, want: true},
		{name: "blank", input: " \t "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct{ Messages []struct{ Content string } }
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&request)) || !assert.Len(t, request.Messages, 2) {
					return
				}
				prompt := request.Messages[1].Content
				if tt.want {
					assert.Contains(t, prompt, brief)
					assert.Contains(t, prompt, "styling context only")
				} else {
					assert.NotContains(t, prompt, "USER PREFERENCES")
				}
				encodeChatResponse(t, w, brief)
			})
			var logs bytes.Buffer
			client.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			_, err := client.SuggestOutfit(t.Context(), SuggestOutfitInput{Brief: tt.input})
			require.NoError(t, err)
			if tt.want {
				assert.NotContains(t, logs.String(), brief)
			}
		})
	}
}

func TestUnitSuggestOutfitTripContext(t *testing.T) {
	const trip = "Trip to Lisbon on Sat 9 Jan. Prefer items already packed."
	client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []struct{ Content string } }
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&request)) || !assert.Len(t, request.Messages, 2) {
			return
		}
		assert.Contains(t, request.Messages[1].Content, "TRIP CONTEXT: "+trip)
		encodeChatResponse(t, w, "")
	})

	_, err := client.SuggestOutfit(t.Context(), SuggestOutfitInput{Context: trip})

	require.NoError(t, err)
}
