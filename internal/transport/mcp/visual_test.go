package mcp_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/visual"
)

func TestUnitMCPVisualTools(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID, lookID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	keyword := service.Item{ID: itemID, Name: "Cosy knit", Category: "Tops"}
	look := service.Item{ID: lookID, Name: "Cable jumper", Category: "Tops"}
	smallPNG := base64.StdEncoding.EncodeToString(encodePNG(t))
	tooLarge := base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 700<<10)...))

	tests := []struct {
		name      string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
	}{
		{
			name: "search items labels keyword and looks-like hits", tool: "search_items", args: `{"query":"cosy knit","limit":5}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "cosy knit"}).Return([]service.Item{keyword}, nil)
				env.visual.EXPECT().SearchText(mock.Anything, visual.SearchTextInput{Query: "cosy knit", Exclude: map[uuid.UUID]bool{itemID: true}}).
					Return([]visual.Hit{{Item: look, Score: 0.75}}, nil)
			},
			wantJSON: []string{`"match":"keyword","name":"Cosy knit"`, `"match":"looks_like","name":"Cable jumper","score":0.75`, `"total":2`},
		},
		{
			name: "search items keeps keyword hits first under the limit", tool: "search_items", args: `{"query":"cosy knit","limit":1}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "cosy knit"}).Return([]service.Item{keyword}, nil)
			},
			wantJSON: []string{`"match":"keyword"`, `"total":1`},
		},
		{
			name: "find similar items returns scores", tool: "find_similar_items", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.visual.EXPECT().Similar(mock.Anything, itemID).Return([]visual.Hit{{Item: look, Score: 0.8}}, nil)
			},
			wantJSON: []string{`"name":"Cable jumper"`, `"score":0.8`},
		},
		{
			name: "find similar items rejects an unknown item", tool: "find_similar_items", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.visual.EXPECT().Similar(mock.Anything, itemID).Return(nil, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name: "image search returns hits", tool: "search_items_by_image", args: fmt.Sprintf(`{"image_base64":%q}`, smallPNG),
			setup: func(env *testEnv) {
				env.visual.EXPECT().SearchPhoto(mock.Anything, mock.Anything).Return([]visual.HitGroup{{Category: "Tops", Hits: []visual.Hit{{Item: look, Score: 0.9}}}}, nil)
			},
			wantJSON: []string{`"name":"Cable jumper"`, `"score":0.9`},
		},
		{name: "image search rejects more than 700 KB", tool: "search_items_by_image", args: fmt.Sprintf(`{"image_base64":%q}`, tooLarge), wantError: "image too large: downscale to under 700 KB"},
		{name: "image search rejects non-images", tool: "search_items_by_image", args: fmt.Sprintf(`{"image_base64":%q}`, base64.StdEncoding.EncodeToString([]byte("hello"))), wantError: "JPEG, PNG or WebP"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newTestEnvWith(t, true)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})

			result := env.callTool(t, token, tt.tool, tt.args)

			if tt.wantError != "" {
				require.True(t, result.IsError, "expected tool error")
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			for _, want := range tt.wantJSON {
				assert.Contains(t, string(raw), want)
			}
		})
	}
}

func TestUnitMCPVisualToolsHiddenWhenOff(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		visualOn bool
	}{
		{name: "off", visualOn: false},
		{name: "on", visualOn: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newTestEnvWith(t, tt.visualOn)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: uuid.Must(uuid.NewV7())}, nil)
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})

			resp := env.post(t, token, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)

			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			for _, tool := range []string{"find_similar_items", "search_items_by_image"} {
				assert.Equal(t, tt.visualOn, strings.Contains(string(raw), fmt.Sprintf(`"name":%q`, tool)), tool)
			}
		})
	}
}

func encodePNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	return buf.Bytes()
}
