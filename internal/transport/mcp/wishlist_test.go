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

func TestUnitMCPWishlistEdits(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	wantID := uuid.Must(uuid.NewV7())
	uk9 := &service.Size{System: service.SizeUK, Value: "9"}
	boots := service.Want{
		ID: wantID, Kind: service.WantStyle, Name: "Chelsea boots", Notes: "Suede", Brand: "Grenson",
		Category: "Shoes", Swatch: "Brown", Formality: "smart_casual", Size: uk9,
	}
	loafers := service.Want{
		ID: wantID, Kind: service.WantProduct, Name: "Loafers", Category: "Shoes",
		Links: []service.WantLink{{URL: "https://shop.example.com/loafers"}},
	}

	tests := []struct {
		name      string
		scopes    string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
	}{
		{
			name: "update needs write", tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"name":"Boots"}`, wantID),
			wantError: "lacks the write scope",
		},
		{
			name: "update keeps every field that is not sent", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"name":" Suede Chelsea boots "}`, wantID),
			setup: func(env *testEnv) {
				updated := boots
				updated.Name = "Suede Chelsea boots"
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(boots, nil).Once()
				env.wantsW.EXPECT().UpdateWant(mock.Anything, service.UpdateWantInput{
					ID: wantID, Name: "Suede Chelsea boots", Notes: "Suede", Brand: "Grenson", Category: "Shoes",
					Swatch: "Brown", Formality: "smart_casual", Size: uk9,
				}).Return(nil)
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(updated, nil).Once()
			},
			wantJSON: []string{`"name":"Suede Chelsea boots"`, `"brand":"Grenson"`, `"size":"UK 9"`},
		},
		{
			name: "update normalises and clears fields", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"notes":"","swatch":"black","formality":"","category":"tops","size":{}}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(boots, nil).Once()
				env.wantsW.EXPECT().UpdateWant(mock.Anything, service.UpdateWantInput{
					ID: wantID, Name: "Chelsea boots", Brand: "Grenson", Category: "Tops", Swatch: "Black",
				}).Return(nil)
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(boots, nil).Once()
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "update sets a size", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"size":{"system":"eu","value":"43"}}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(boots, nil).Once()
				env.wantsW.EXPECT().UpdateWant(mock.Anything, service.UpdateWantInput{
					ID: wantID, Name: "Chelsea boots", Notes: "Suede", Brand: "Grenson", Category: "Shoes",
					Swatch: "Brown", Formality: "smart_casual", Size: &service.Size{System: service.SizeEU, Value: "43"},
				}).Return(nil)
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(boots, nil).Once()
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "update keeps a product's shop link", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"brand":"Loake"}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(loafers, nil).Once()
				env.wantsW.EXPECT().UpdateWant(mock.Anything, service.UpdateWantInput{
					ID: wantID, Name: "Loafers", URL: "https://shop.example.com/loafers", Brand: "Loake", Category: "Shoes",
				}).Return(nil)
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(loafers, nil).Once()
			},
			wantJSON: []string{`"links":["https://shop.example.com/loafers"]`},
		},
		{
			name: "update counts characters, not bytes", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"brand":%q}`, wantID, strings.Repeat("é", 100)),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(loafers, nil).Once()
				env.wantsW.EXPECT().UpdateWant(mock.Anything, service.UpdateWantInput{
					ID: wantID, Name: "Loafers", URL: "https://shop.example.com/loafers", Brand: strings.Repeat("é", 100), Category: "Shoes",
				}).Return(nil)
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(loafers, nil).Once()
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "update needs a field to change", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q}`, wantID),
			wantError: "send at least one field to change",
		},
		{
			name: "update rejects an empty name", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"name":" "}`, wantID),
			wantError: "name can't be empty",
		},
		{
			name: "update rejects an unknown category", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"category":"Knitwear"}`, wantID),
			wantError: "category must be one of",
		},
		{
			name: "update rejects an unknown swatch", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"swatch":"teal"}`, wantID),
			wantError: "swatch must be one of",
		},
		{
			name: "update rejects a long brand", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"brand":%q}`, wantID, strings.Repeat("b", 101)),
			wantError: "field too long",
		},
		{
			name: "update of a missing entry", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"name":"Boots"}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{}, fmt.Errorf("failed to get want: %w", service.ErrNotFound))
			},
			wantError: "not found",
		},
		{
			name: "update passes size errors through", scopes: writeScope,
			tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"size":{"system":"letter","value":"M"}}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().GetWant(mock.Anything, wantID).Return(boots, nil)
				env.wantsW.EXPECT().UpdateWant(mock.Anything, mock.Anything).Return(service.SizeSystemError{System: service.SizeLetter, Category: "Shoes"})
			},
			wantError: "invalid input: size system not allowed for category",
		},
		{
			name: "delete needs write", tool: "delete_wishlist", args: fmt.Sprintf(`{"id":%q}`, wantID),
			wantError: "lacks the write scope",
		},
		{
			name: "delete an entry", scopes: writeScope,
			tool: "delete_wishlist", args: fmt.Sprintf(`{"id":%q}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().DeleteWant(mock.Anything, wantID).Return(nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name: "delete a missing entry", scopes: writeScope,
			tool: "delete_wishlist", args: fmt.Sprintf(`{"id":%q}`, wantID),
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().DeleteWant(mock.Anything, wantID).Return(service.ErrNotFound)
			},
			wantError: "not found",
		},
		{
			name: "delete with a bad id", scopes: writeScope,
			tool: "delete_wishlist", args: `{"id":"nope"}`,
			wantError: "is not a valid id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(readScope + " " + tt.scopes)})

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
