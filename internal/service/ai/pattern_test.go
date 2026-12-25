package ai

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/patterns"
)

func TestUnitPatternPrompts(t *testing.T) {
	t.Parallel()

	for _, v := range patterns.Values {
		assert.Contains(t, analyzeImagePrompt, v)
		assert.Contains(t, extractProductPrompt, v)
	}
	assert.Contains(t, analyzeImagePrompt, "What is the main fabric pattern?")
	assert.Contains(t, extractProductPrompt, "In pattern pick")
	assert.Contains(t, schemaString(AnalyzeResult{}), `"pattern"`)
	assert.Contains(t, schemaString(ProductExtract{}), `"pattern"`)
}

func TestUnitSuggestPatternParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		reply   string
		want    string
		wantErr error
	}{
		{name: "listed value", reply: `{"pattern":"polka_dot"}`, want: "polka_dot"},
		{name: "label", reply: `{"pattern":"Houndstooth"}`, want: "houndstooth"},
		{name: "unknown value", reply: `{"pattern":"spotted"}`, wantErr: ErrUnparsableResponse},
		{name: "not json", reply: "stripes", wantErr: ErrUnparsableResponse},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Contains(t, string(body), `"model":"test-vision"`)
				assert.Contains(t, string(body), "Oxford Shirt")
				assert.Contains(t, string(body), "data:image/png;base64,YQ==")
				encodeChatResponse(t, w, tt.reply)
			})

			got, err := client.SuggestPattern(t.Context(), PatternInput{
				Name: "Oxford Shirt", Color: "Sky", Photo: RatingPhoto{Label: "Item cover", ContentType: "image/png", Base64: "YQ=="},
			})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
