package mcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitMCPItemPhotoEdits(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	args := fmt.Sprintf(`{"item_id":%q,"photo_id":%q}`, itemID, photoID)
	swapped := service.Item{
		ID: itemID, Name: "Oxford shirt", Category: "Tops", ImageURL: "/images/side.png",
		Photos: []service.ItemPhoto{{ID: photoID, ImageURL: "/images/front.png"}},
	}
	trimmed := service.Item{ID: itemID, Name: "Oxford shirt", Category: "Tops", ImageURL: "/images/front.png"}

	tests := []toolCase{
		{name: "set cover needs write", tool: "set_item_cover", args: args, wantError: "lacks the write scope"},
		{
			name: "set cover swaps the photo with the cover", scopes: writeScope, tool: "set_item_cover", args: args,
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemPhotoAsCover(mock.Anything, itemID, photoID).Return(nil)
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(swapped, nil)
				env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil)
			},
			wantJSON: []string{
				`"image_url":"/images/side.png"`,
				fmt.Sprintf(`"photos":[{"cover":true,"url":"/images/side.png"},{"id":%q,"url":"/images/front.png"}]`, photoID),
			},
		},
		{
			name: "set cover on another user's item or an unknown photo", scopes: writeScope, tool: "set_item_cover", args: args,
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemPhotoAsCover(mock.Anything, itemID, photoID).Return(service.ErrItemNotFound)
			},
			wantError: fmt.Sprintf("failed to find photo %s on that item: not found", photoID),
		},
		{
			name: "set cover with a bad photo id", scopes: writeScope, tool: "set_item_cover",
			args: fmt.Sprintf(`{"item_id":%q,"photo_id":"cover"}`, itemID), wantError: `"cover" is not a valid id`,
		},
		{
			name: "set cover with a bad item id", scopes: writeScope, tool: "set_item_cover",
			args: fmt.Sprintf(`{"item_id":"","photo_id":%q}`, photoID), wantError: "is not a valid id",
		},
		{
			name: "set cover hides internal errors", scopes: writeScope, tool: "set_item_cover", args: args,
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemPhotoAsCover(mock.Anything, itemID, photoID).Return(assert.AnError)
			},
			wantError: "failed to run set_item_cover",
		},
		{name: "delete photo needs write", tool: "delete_item_photo", args: args, wantError: "lacks the write scope"},
		{
			name: "delete photo returns the item without it", scopes: writeScope, tool: "delete_item_photo", args: args,
			setup: func(env *testEnv) {
				env.items.EXPECT().DeleteItemPhoto(mock.Anything, itemID, photoID).Return(nil)
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(trimmed, nil)
				env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil)
			},
			wantJSON: []string{`"photos":[{"cover":true,"url":"/images/front.png"}]`},
			wantNot:  []string{photoID.String()},
		},
		{
			name: "delete photo of another user's item or an unknown photo", scopes: writeScope, tool: "delete_item_photo", args: args,
			setup: func(env *testEnv) {
				env.items.EXPECT().DeleteItemPhoto(mock.Anything, itemID, photoID).Return(service.ErrItemNotFound)
			},
			wantError: "not found",
		},
		{
			name: "delete photo with a bad id", scopes: writeScope, tool: "delete_item_photo",
			args: fmt.Sprintf(`{"item_id":%q,"photo_id":"x"}`, itemID), wantError: `"x" is not a valid id`,
		},
	}

	runToolCases(t, userID, tests)
}

type toolCase struct {
	name      string
	scopes    string
	tool      string
	args      string
	setup     func(env *testEnv)
	wantError string
	wantJSON  []string
	wantNot   []string
}

func runToolCases(t *testing.T, userID uuid.UUID, tests []toolCase) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(fmt.Sprintf("%s %s", readScope, tt.scopes))})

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
			for _, not := range tt.wantNot {
				assert.NotContains(t, string(raw), not)
			}
		})
	}
}
