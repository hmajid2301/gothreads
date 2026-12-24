package mcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
)

func TestUnitMCPCollections(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	collectionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	ten := 10
	capsule := service.Collection{ID: collectionID, Name: "Capsule", Season: "autumn", Target: &ten, Active: 7}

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
			name: "list collections", tool: "list_collections", args: `{}`,
			setup: func(env *testEnv) {
				env.collections.EXPECT().List(mock.Anything, "").Return([]service.Collection{capsule}, nil)
			},
			wantJSON: []string{`"name":"Capsule"`, `"active_count":7`, `"target":10`, `"season":"autumn"`},
		},
		{
			name: "get collection with count and items", tool: "get_collection", args: fmt.Sprintf(`{"collection_id":%q}`, collectionID),
			setup: func(env *testEnv) {
				env.collections.EXPECT().Get(mock.Anything, collectionID).Return(service.CollectionDetail{
					Collection: capsule,
					Groups:     []service.SlotGroup{{Label: "Bottoms", Items: []service.Item{{ID: itemID, Name: "Suit", Category: "Outerwear", OuterwearType: "Suit"}}}},
					Archived:   []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Old tee", Category: "Tops", Archived: true}},
					Count:      outfitformula.Result{Valid: 4, Good: 3, OK: 1, Layers: 2, Rejected: outfitformula.Rejections{Colour: 5}},
				}, nil)
			},
			wantJSON: []string{`"valid":4`, `"good":3`, `"layers":2`, `"colour":5`, `"slot":"Bottoms"`, `"archived":true`, `"name":"Old tee"`},
		},
		{
			name: "get missing collection", tool: "get_collection", args: fmt.Sprintf(`{"collection_id":%q}`, collectionID),
			setup: func(env *testEnv) {
				env.collections.EXPECT().Get(mock.Anything, collectionID).Return(service.CollectionDetail{}, service.ErrCollectionNotFound)
			},
			wantError: "collection not found",
		},
		{name: "get with a bad id", tool: "get_collection", args: `{"collection_id":"nope"}`, wantError: "not a valid id"},
		{name: "create needs write", tool: "create_collection", args: `{"name":"Capsule"}`, wantError: "lacks the write scope"},
		{
			name: "create", scopes: writeScope, tool: "create_collection", args: fmt.Sprintf(`{"name":"Capsule","target":10,"item_ids":[%q]}`, itemID),
			setup: func(env *testEnv) {
				env.collections.EXPECT().Create(mock.Anything, service.CreateCollectionInput{UserID: userID, Name: "Capsule", Target: &ten, ItemIDs: []uuid.UUID{itemID}}).Return(capsule, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, collectionID)},
		},
		{
			name: "create with a taken name", scopes: writeScope, tool: "create_collection", args: `{"name":"Capsule"}`,
			setup: func(env *testEnv) {
				env.collections.EXPECT().Create(mock.Anything, mock.Anything).Return(service.Collection{}, service.ErrCollectionNameTaken)
			},
			wantError: "collection name taken",
		},
		{
			name: "add to collection", scopes: writeScope, tool: "add_to_collection", args: fmt.Sprintf(`{"collection_id":%q,"item_ids":[%q]}`, collectionID, itemID),
			setup: func(env *testEnv) {
				env.collections.EXPECT().AddItems(mock.Anything, collectionID, []uuid.UUID{itemID}).Return(0, nil)
			},
			wantJSON: []string{`"added":0`},
		},
		{name: "add needs items", scopes: writeScope, tool: "add_to_collection", args: fmt.Sprintf(`{"collection_id":%q,"item_ids":[]}`, collectionID), wantError: "item_ids needs"},
		{
			name: "remove from collection", scopes: writeScope, tool: "remove_from_collection", args: fmt.Sprintf(`{"collection_id":%q,"item_id":%q}`, collectionID, itemID),
			setup: func(env *testEnv) {
				env.collections.EXPECT().RemoveItem(mock.Anything, collectionID, itemID).Return(nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name: "delete collection", scopes: writeScope, tool: "delete_collection", args: fmt.Sprintf(`{"collection_id":%q}`, collectionID),
			setup: func(env *testEnv) {
				env.collections.EXPECT().Delete(mock.Anything, collectionID).Return(nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{name: "delete needs write", tool: "delete_collection", args: fmt.Sprintf(`{"collection_id":%q}`, collectionID), wantError: "lacks the write scope"},
		{
			name: "suggest from a collection's saved outfits", tool: "suggest_outfits_for_day", args: fmt.Sprintf(`{"collection_id":%q}`, collectionID),
			setup: func(env *testEnv) {
				env.weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
				env.outfits.EXPECT().SuggestSavedForDay(mock.Anything, service.SuggestForDayInput{Day: today, Limit: 3, CollectionID: &collectionID}).
					Return([]service.OutfitSuggestion{{Outfit: service.Outfit{ID: outfitID, Name: "Capsule look"}, Reason: "Never worn"}}, nil)
			},
			wantJSON: []string{`"name":"Capsule look"`},
		},
		{name: "suggest with a bad collection id", tool: "suggest_outfits_for_day", args: `{"collection_id":"nope"}`, wantError: "not a valid id"},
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
