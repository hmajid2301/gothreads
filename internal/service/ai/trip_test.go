package ai

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitAITripSuggestion(t *testing.T) {
	const id = "b7817e19-dca2-4ccd-a867-9f145fb9888e"
	tests := []struct {
		name, response string
		valid          bool
	}{
		{"fenced JSON", "```json\n{\"days\":[{\"date\":\"2027-06-12\",\"title\":\"Walk\",\"item_ids\":[\"" + id + "\"]}],\"notes\":\"Rewear\"}\n```", true},
		{"partially malformed", `{"days":[{"date":1},{"date":"2027-06-12","title":"Walk","item_ids":["` + id + `"]}],"notes":"Rewear"}`, true},
		{"invalid JSON", "not JSON", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := make(chan string, 1)
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				request <- string(body)
				encodeChatResponse(t, w, tt.response)
			})
			day := TripSuggestionDay{Date: "2027-06-12", Title: "Walk", ItemIDs: []string{id}}
			out, err := client.SuggestTrip(t.Context(), SuggestTripInput{Destination: "Lisbon", Depart: "2027-06-12", Return: "2027-06-14", Preferences: "Dinner by the sea", Bag: "carry-on", ShoeCap: 1, Wardrobe: []TripWardrobeItem{{ID: id, Name: "Linen shirt", Category: "Tops", Color: "Green"}}, CurrentLooks: []TripSuggestionDay{day}, Extras: []string{id}})
			if tt.valid {
				require.NoError(t, err)
				require.Equal(t, TripSuggestion{Days: []TripSuggestionDay{day}, Notes: "Rewear"}, out)
			} else {
				require.ErrorIs(t, err, ErrUnparsableResponse)
			}
			select {
			case sent := <-request:
				for _, text := range []string{"Lisbon", "2027-06-12", "2027-06-14", `\"shoe_cap\":1`, "Linen shirt", "Tops", "Green", id, "Dinner by the sea", "current_looks", "extras"} {
					require.Contains(t, sent, text)
				}
				require.Contains(t, sent, "Treat current_looks as fixed")
				require.Contains(t, sent, "Propose looks only for dates not listed in current_looks")
				require.NotContains(t, sent, "image_url")
				require.NotContains(t, sent, "forecast")
			default:
				t.Fatal("no provider request")
			}
		})
	}
}
