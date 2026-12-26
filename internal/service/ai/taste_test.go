package ai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitSummarizeTaste(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("word ", 50)
	many := make([]string, 10)
	for i := range many {
		many[i] = fmt.Sprintf(`"Bullet %d"`, i+1)
	}

	tests := []struct {
		name    string
		reply   string
		want    []string
		wantErr error
	}{
		{
			name:  "plain bullets",
			reply: `{"bullets":["Leans towards navy and grey.","Swaps out brown loafers often."]}`,
			want:  []string{"Leans towards navy and grey.", "Swaps out brown loafers often."},
		},
		{
			name:  "bullets nested under an echoed schema properties key",
			reply: `{"properties":{"bullets":["Leans towards brown and rust."]}}`,
			want:  []string{"Leans towards brown and rust."},
		},
		{
			name:  "tidies markers, blanks and repeats",
			reply: `{"bullets":["- Prefers  smart casual ","","• Prefers smart casual","* Rarely picks suits"]}`,
			want:  []string{"Prefers smart casual", "Rarely picks suits"},
		},
		{
			name:  "keeps eight bullets",
			reply: fmt.Sprintf(`{"bullets":[%s]}`, strings.Join(many, ",")),
			want:  []string{"Bullet 1", "Bullet 2", "Bullet 3", "Bullet 4", "Bullet 5", "Bullet 6", "Bullet 7", "Bullet 8"},
		},
		{
			name:  "cuts long bullets at a word",
			reply: fmt.Sprintf(`{"bullets":[%q]}`, long),
			want:  []string{strings.TrimSpace(long[:maxTasteBulletLen-1])},
		},
		{name: "no bullets", reply: `{"bullets":[]}`, wantErr: ErrUnparsableResponse},
		{name: "not json", reply: `navy`, wantErr: ErrUnparsableResponse},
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

			got, err := aiClient.SummarizeTaste(t.Context(), TasteSummaryInput{Facts: []string{
				"Colours swapped out most: Brown (3 times)",
				"Best-rated outfits: Weekend tee (9/10)",
			}})

			sent, _ := prompt.Load().(string)
			assert.Contains(t, sent, "Summarise my clothing taste")
			assert.Contains(t, sent, "- Colours swapped out most: Brown (3 times)")
			assert.Contains(t, sent, "- Best-rated outfits: Weekend tee (9/10)")
			assert.Contains(t, sent, "Use British English spelling")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			for _, b := range got {
				assert.LessOrEqual(t, len([]rune(b)), maxTasteBulletLen)
			}
		})
	}
}

func TestUnitSummarizeTasteSkipsEmptyFacts(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		encodeChatResponse(t, w, `{"bullets":["x"]}`)
	})

	got, err := aiClient.SummarizeTaste(t.Context(), TasteSummaryInput{})

	require.NoError(t, err)
	assert.Nil(t, got)
	assert.Zero(t, calls.Load())
}
