package ai

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitSuggestSwatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		reply   string
		want    string
		wantErr error
	}{
		{name: "listed swatch", reply: `{"color_swatch":"Light blue"}`, want: "Light blue"},
		{name: "case insensitive", reply: `{"color_swatch":"navy"}`, want: "Navy"},
		{name: "unlisted swatch", reply: `{"color_swatch":"Teal"}`, wantErr: ErrUnparsableResponse},
		{name: "not json", reply: "Navy", wantErr: ErrUnparsableResponse},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Contains(t, string(body), `"model":"test-vision"`)
				assert.Contains(t, string(body), "Light blue, Navy")
				assert.Contains(t, string(body), "Oxford Shirt")
				assert.Contains(t, string(body), "data:image/png;base64,YQ==")
				encodeChatResponse(t, w, tt.reply)
			})

			got, err := client.SuggestSwatch(t.Context(), SwatchInput{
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
