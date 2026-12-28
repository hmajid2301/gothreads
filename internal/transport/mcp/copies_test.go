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
	"gothreads/internal/service/visual"
)

func TestUnitMCPCopyTools(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	socksID, secondID, thirdID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	teeID := uuid.Must(uuid.NewV7())
	socks := service.Item{ID: socksID, Name: "Navy socks", Category: "Accessories", GroupID: &socksID}
	second := service.Item{ID: secondID, Name: "Navy socks", Category: "Accessories", GroupID: &socksID, WearCount: 2, InWash: true}
	third := service.Item{ID: thirdID, Name: "Navy socks", Category: "Accessories", GroupID: &socksID, Archived: true}
	tee := service.Item{ID: teeID, Name: "White tee", Category: "Tops"}
	group := []service.Item{socks, second, third}

	tests := []struct {
		name      string
		visual    bool
		scopes    string
		tool      string
		args      string
		setup     func(*testEnv)
		wantError string
		wantJSON  []string
		notJSON   []string
	}{
		{
			name: "create_item with a quantity makes one copy group", scopes: writeScope, tool: "create_item",
			args: `{"name":"Navy socks","category":"Accessories","quantity":3}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().CreateItem(mock.Anything, userID, service.CreateItemInput{Name: "Navy socks", Category: "Accessories", Quantity: 3}).Return(socks, nil)
				env.items.EXPECT().GetItem(mock.Anything, socksID).Return(socks, nil)
				env.items.EXPECT().ListCopies(mock.Anything, &socksID).Return([]service.Item{socks, second, {ID: thirdID, GroupID: &socksID}}, nil)
			},
			wantJSON: []string{`"copy_count":3`, secondID.String(), thirdID.String()},
		},
		{
			name: "create_item refuses a quantity of 0", scopes: writeScope, tool: "create_item",
			args: `{"name":"Navy socks","category":"Accessories","quantity":0}`, wantError: "quantity must be 1 to 12",
		},
		{
			name: "create_item refuses a quantity over 12", scopes: writeScope, tool: "create_item",
			args: `{"name":"Navy socks","category":"Accessories","quantity":13}`, wantError: "quantity must be 1 to 12",
		},
		{
			name: "get_item lists the other copies", tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, socksID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, socksID).Return(socks, nil)
				env.items.EXPECT().ListCopies(mock.Anything, &socksID).Return(group, nil)
			},
			wantJSON: []string{
				`"copy_count":2`,
				fmt.Sprintf(`{"archived":false,"id":%q,"in_wash":true,"wear_count":2}`, secondID),
				fmt.Sprintf(`{"archived":true,"id":%q,"in_wash":false,"wear_count":0}`, thirdID),
			},
			notJSON: []string{fmt.Sprintf(`"copies":[{"archived":false,"id":%q`, socksID)},
		},
		{
			name: "get_item on a single item has a count of one", tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, teeID),
			setup:    func(env *testEnv) { env.items.EXPECT().GetItem(mock.Anything, teeID).Return(tee, nil) },
			wantJSON: []string{`"copy_count":1`},
			notJSON:  []string{`"copies"`},
		},
		{
			name: "search_items collapses a copy group", tool: "search_items", args: `{"query":"navy"}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "navy"}).Return([]service.Item{socks, second, tee}, nil)
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{}).Return([]service.Item{socks, second, tee}, nil)
			},
			wantJSON: []string{`"total":2`, `"copy_count":2`, `"copy_count":1`},
			notJSON:  []string{secondID.String()},
		},
		{
			name: "search_items counts the whole group when a filter matches only some copies", tool: "search_items", args: `{"query":"navy"}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "navy"}).Return([]service.Item{second}, nil)
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{}).Return([]service.Item{socks, second, tee}, nil)
			},
			wantJSON: []string{`"total":1`, `"copy_count":2`},
		},
		{
			name: "search_items lists every copy with expand_copies", tool: "search_items", args: `{"query":"navy","expand_copies":true}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "navy"}).Return([]service.Item{socks, second, tee}, nil)
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{}).Return([]service.Item{socks, second, tee}, nil)
			},
			wantJSON: []string{`"total":3`, secondID.String()},
		},
		{
			name: "add_item_copies needs write", tool: "add_item_copies", args: fmt.Sprintf(`{"item_id":%q,"count":1}`, socksID),
			wantError: "lacks the write scope",
		},
		{
			name: "add_item_copies adds and returns the group", scopes: writeScope, tool: "add_item_copies", args: fmt.Sprintf(`{"item_id":%q,"count":2}`, teeID),
			setup: func(env *testEnv) {
				grouped := tee
				grouped.GroupID = &teeID
				env.items.EXPECT().AddItemCopies(mock.Anything, service.AddItemCopiesInput{UserID: userID, ItemID: teeID, Count: 2}).Return([]service.Item{{}, {}}, nil)
				env.items.EXPECT().GetItem(mock.Anything, teeID).Return(grouped, nil)
				env.items.EXPECT().ListCopies(mock.Anything, &teeID).Return([]service.Item{grouped, {ID: secondID}, {ID: thirdID}}, nil)
			},
			wantJSON: []string{`"copy_count":3`},
		},
		{
			name: "add_item_copies refuses 12 at once", scopes: writeScope, tool: "add_item_copies", args: fmt.Sprintf(`{"item_id":%q,"count":12}`, teeID),
			wantError: "count must be 1 to 11",
		},
		{
			name: "add_item_copies past the cap is invalid input", scopes: writeScope, tool: "add_item_copies", args: fmt.Sprintf(`{"item_id":%q,"count":5}`, socksID),
			setup: func(env *testEnv) {
				env.items.EXPECT().AddItemCopies(mock.Anything, mock.Anything).Return(nil, service.ErrTooManyCopies)
			},
			wantError: "invalid input: you can own at most 12 copies",
		},
		{
			name: "group_items_as_copies needs two items", scopes: writeScope, tool: "group_items_as_copies", args: fmt.Sprintf(`{"item_ids":[%q]}`, socksID),
			wantError: "at least 2 items",
		},
		{
			name: "group_items_as_copies merges and renames", scopes: writeScope, tool: "group_items_as_copies",
			args: fmt.Sprintf(`{"item_ids":[%q,%q],"name":"  Navy socks "}`, socksID, teeID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GroupItemsAsCopies(mock.Anything, service.GroupCopiesInput{ItemIDs: []uuid.UUID{socksID, teeID}, Name: "Navy socks"}).Return(group, nil)
			},
			wantJSON: []string{`"copy_count":2`, thirdID.String()},
		},
		{
			name: "group_items_as_copies refuses mixed categories", scopes: writeScope, tool: "group_items_as_copies",
			args: fmt.Sprintf(`{"item_ids":[%q,%q]}`, socksID, teeID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GroupItemsAsCopies(mock.Anything, mock.Anything).Return(nil, service.ErrMixedCategories)
			},
			wantError: "invalid input: copies must all be in one category",
		},
		{
			name: "find_duplicates says when the photo is still indexing", visual: true, tool: "find_duplicates", args: fmt.Sprintf(`{"item_id":%q}`, socksID),
			setup: func(env *testEnv) {
				env.visual.EXPECT().Duplicates(mock.Anything, socksID).Return(visual.DuplicateState{Pending: true}, nil)
			},
			wantJSON: []string{`"pending":true`, "still being indexed"},
		},
		{
			name: "find_duplicates lists scored look-alikes with their copy counts", visual: true, tool: "find_duplicates", args: fmt.Sprintf(`{"item_id":%q}`, teeID),
			setup: func(env *testEnv) {
				hit := socks
				hit.CopyCount = 2
				env.visual.EXPECT().Duplicates(mock.Anything, teeID).Return(visual.DuplicateState{Hits: []visual.Hit{{Item: hit, Score: 0.95}}}, nil)
			},
			wantJSON: []string{`"copy_count":2`, `"score":0.95`, socksID.String()},
		},
		{
			name: "dismiss_duplicate needs write", visual: true, tool: "dismiss_duplicate",
			args: fmt.Sprintf(`{"item_id":%q,"other_item_id":%q}`, teeID, socksID), wantError: "lacks the write scope",
		},
		{
			name: "dismiss_duplicate stores the pair", visual: true, scopes: writeScope, tool: "dismiss_duplicate",
			args: fmt.Sprintf(`{"item_id":%q,"other_item_id":%q}`, teeID, socksID),
			setup: func(env *testEnv) {
				env.visual.EXPECT().DismissDuplicate(mock.Anything, visual.DismissInput{ItemID: teeID, OtherItemID: socksID}).Return(nil)
			},
			wantJSON: []string{`"dismissed":true`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnvWith(t, tt.visual)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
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
			for _, not := range tt.notJSON {
				assert.NotContains(t, string(raw), not)
			}
		})
	}
}
