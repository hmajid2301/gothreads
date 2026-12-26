package ai

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitRankGaps(t *testing.T) {
	t.Parallel()

	gaps := []GapCandidate{
		{Key: "bottom:Navy:smart_casual", Slot: "bottoms", Swatch: "Navy", Formality: "smart_casual", NewOutfits: 14},
		{Key: "shoes::smart", Slot: "shoes", Formality: "smart", NewOutfits: 9},
		{Key: "top:White:casual", Slot: "tops", Swatch: "White", Formality: "casual", NewOutfits: 4},
	}
	longName := strings.Repeat("n", 60)
	longReason := strings.Repeat("r", 200)

	tests := []struct {
		name    string
		reply   string
		want    []RankedGap
		wantErr error
	}{
		{
			name:  "keeps the AI order",
			reply: `{"ranked":[{"key":"shoes::smart","name":"Brown derbies","reason":"Lifts every smart outfit."},{"key":"bottom:Navy:smart_casual","name":"Navy chinos","reason":"Goes with all your tops."},{"key":"top:White:casual","name":"White tee","reason":"An easy basic."}]}`,
			want: []RankedGap{
				{Key: "shoes::smart", Name: "Brown derbies", Reason: "Lifts every smart outfit."},
				{Key: "bottom:Navy:smart_casual", Name: "Navy chinos", Reason: "Goes with all your tops."},
				{Key: "top:White:casual", Name: "White tee", Reason: "An easy basic."},
			},
		},
		{
			name:  "drops unknown and repeated keys and appends missing ones in rule order",
			reply: `{"ranked":[{"key":"top:White:casual","name":"White tee","reason":"Basic."},{"key":"dress::formal","name":"Gown","reason":"x"},{"key":"top:White:casual","name":"Again","reason":"x"}]}`,
			want: []RankedGap{
				{Key: "top:White:casual", Name: "White tee", Reason: "Basic."},
				{Key: "bottom:Navy:smart_casual"},
				{Key: "shoes::smart"},
			},
		},
		{
			name:  "truncates long names and reasons",
			reply: `{"ranked":[{"key":"shoes::smart","name":"` + longName + `","reason":"` + longReason + `"}]}`,
			want: []RankedGap{
				{Key: "shoes::smart", Name: longName[:maxGapName], Reason: longReason[:maxGapReason]},
				{Key: "bottom:Navy:smart_casual"},
				{Key: "top:White:casual"},
			},
		},
		{name: "unparsable reply", reply: `not json`, wantErr: ErrUnparsableResponse},
		{name: "missing ranked key", reply: `{"answer":"shoes"}`, wantErr: ErrUnparsableResponse},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var prompt atomic.Value
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				prompt.Store(string(body))
				encodeChatResponse(t, w, tt.reply)
			})

			got, err := aiClient.RankGaps(t.Context(), RankGapsInput{
				Gaps:     gaps,
				Wardrobe: []WardrobeCount{{Slot: "tops", Swatch: "Grey", Formality: "casual", Count: 3}},
			})

			sent, _ := prompt.Load().(string)
			assert.Contains(t, sent, "Rank these wardrobe gaps")
			assert.Contains(t, sent, `- bottom:Navy:smart_casual | bottoms | Navy | smart_casual | +14`)
			assert.Contains(t, sent, `- shoes::smart | shoes | any | smart | +9`)
			assert.Contains(t, sent, `- tops | Grey | casual | 3`)
			assert.NotContains(t, sent, `"image_url"`)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
