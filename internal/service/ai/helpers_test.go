package ai

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitRetryOnce(t *testing.T) {
	t.Parallel()

	errOther := errors.New("boom")

	tests := []struct {
		name      string
		results   []error
		wantCalls int
		wantErr   error
	}{
		{name: "success first time", results: []error{nil}, wantCalls: 1},
		{name: "retries unparsable then succeeds", results: []error{ErrUnparsableResponse, nil}, wantCalls: 2},
		{name: "gives up after second unparsable", results: []error{ErrUnparsableResponse, ErrUnparsableResponse}, wantCalls: 2, wantErr: ErrUnparsableResponse},
		{name: "does not retry other errors", results: []error{errOther}, wantCalls: 1, wantErr: errOther},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			got, err := retryOnce(func() (int, error) {
				err := tt.results[calls]
				calls++
				return calls, err
			})
			assert.Equal(t, tt.wantCalls, calls)
			assert.Equal(t, tt.wantCalls, got)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitCompleteJSON_RetriesUnparsableReplies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		replies   []string
		wantCalls int32
		wantScore int
		wantErr   bool
	}{
		{name: "valid json first time", replies: []string{`{"score": 7, "feedback":"Good outfit"}`}, wantCalls: 1, wantScore: 7},
		{name: "prose then json", replies: []string{"Sure! Here you go", `{"score": 8, "feedback":"Good outfit"}`}, wantCalls: 2, wantScore: 8},
		{name: "broken json then json", replies: []string{`{"score": }`, `{"score": 6, "feedback":"Good outfit"}`}, wantCalls: 2, wantScore: 6},
		{name: "returns an error after two failures", replies: []string{"nope", "still nope"}, wantCalls: 2, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var calls atomic.Int32
			aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, _ *http.Request) {
				n := calls.Add(1)
				encodeChatResponse(t, w, tt.replies[n-1])
			})

			got, err := aiClient.RateOutfit(t.Context(), RateOutfitInput{Items: []ItemSummary{{Name: "Tee", Category: "Tops", Color: "White"}}})

			assert.Equal(t, tt.wantCalls, calls.Load())
			if tt.wantErr {
				require.ErrorIs(t, err, ErrUnparsableResponse)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantScore, got.Score)
		})
	}
}

func TestUnitSummarizeWardrobe(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []WardrobeItem
		want  string
	}{
		{name: "empty", items: nil, want: "No items."},
		{
			name: "counts, wear extremes, colours and materials",
			items: []WardrobeItem{
				{Name: "Oxford Shirt", Category: "Tops", Color: "White", Wears: 12, Materials: []string{"Cotton"}},
				{Name: "Chinos", Category: "Bottoms", Color: "Navy", Wears: 0, Materials: []string{"Cotton", "Elastane"}},
				{Name: "Tee", Category: "Tops", Color: "White", Wears: 4},
			},
			want: "- 3 items, 1 Bottoms, 2 Tops\n" +
				"- most worn: Oxford Shirt (12 wears)\n" +
				"- least worn: Chinos (0 wears)\n" +
				"- colours: Navy, White\n" +
				"- materials: Cotton, Elastane",
		},
		{
			name:  "omits empty colours and materials",
			items: []WardrobeItem{{Name: "Scarf", Category: "Accessories", Wears: 1}},
			want:  "- 1 items, 1 Accessories\n- most worn: Scarf (1 wears)\n- least worn: Scarf (1 wears)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, summarizeWardrobe(tt.items))
		})
	}
}
