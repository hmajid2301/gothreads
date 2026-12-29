package mcp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

func TestUnitMCPLaundry(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	shirtID := uuid.Must(uuid.NewV7())
	sockID := uuid.Must(uuid.NewV7())
	strangerID := uuid.Must(uuid.NewV7())
	tooMany := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("%q,", shirtID), 51), ",")

	tests := []toolCase{
		{name: "mark washed needs write", tool: "mark_washed", args: fmt.Sprintf(`{"item_ids":[%q]}`, shirtID), wantError: "lacks the write scope"},
		{
			name: "mark washed washes each item once in the user's timezone", scopes: writeScope, tool: "mark_washed",
			args: fmt.Sprintf(`{"item_ids":[%q,%q,%q]}`, shirtID, sockID, shirtID),
			setup: func(env *testEnv) {
				env.zone = "Pacific/Auckland"
				for id, threshold := range map[uuid.UUID]int{shirtID: 3, sockID: 1} {
					env.wear.EXPECT().MarkWashed(mock.Anything, id).RunAndReturn(func(ctx context.Context, _ uuid.UUID) (service.Laundry, error) {
						assert.Equal(t, "Pacific/Auckland", clock.Location(ctx).String())
						return service.Laundry{Threshold: threshold}, nil
					}).Once()
				}
			},
			wantJSON: []string{fmt.Sprintf(
				`"items":[{"item_id":%q,"laundry_threshold":3,"washed":true},{"item_id":%q,"laundry_threshold":1,"washed":true}]`, shirtID, sockID,
			)},
		},
		{
			name: "mark washed reports another user's item and washes the rest", scopes: writeScope, tool: "mark_washed",
			args: fmt.Sprintf(`{"item_ids":[%q,%q]}`, strangerID, shirtID),
			setup: func(env *testEnv) {
				env.wear.EXPECT().MarkWashed(mock.Anything, strangerID).Return(service.Laundry{}, service.ErrItemNotFound)
				env.wear.EXPECT().MarkWashed(mock.Anything, shirtID).Return(service.Laundry{Threshold: 3}, nil)
			},
			wantJSON: []string{fmt.Sprintf(
				`"items":[{"error":"item not found","item_id":%q,"washed":false},{"item_id":%q,"laundry_threshold":3,"washed":true}]`, strangerID, shirtID,
			)},
		},
		{name: "mark washed needs an id", scopes: writeScope, tool: "mark_washed", args: `{"item_ids":[]}`, wantError: "item_ids needs 1 to 50 ids"},
		{name: "mark washed takes at most 50 ids", scopes: writeScope, tool: "mark_washed", args: fmt.Sprintf(`{"item_ids":[%s]}`, tooMany), wantError: "item_ids needs 1 to 50 ids"},
		{name: "mark washed rejects a bad id before washing", scopes: writeScope, tool: "mark_washed", args: fmt.Sprintf(`{"item_ids":[%q,"shirt"]}`, shirtID), wantError: `"shirt" is not a valid id`},
		{
			name: "mark washed hides internal errors", scopes: writeScope, tool: "mark_washed", args: fmt.Sprintf(`{"item_ids":[%q]}`, shirtID),
			setup: func(env *testEnv) {
				env.wear.EXPECT().MarkWashed(mock.Anything, shirtID).Return(service.Laundry{}, assert.AnError)
			},
			wantError: "failed to run mark_washed",
		},
		{name: "set in wash needs write", tool: "set_in_wash", args: fmt.Sprintf(`{"item_id":%q,"in_wash":true}`, shirtID), wantError: "lacks the write scope"},
		{
			name: "set in wash puts the item in the wash", scopes: writeScope, tool: "set_in_wash", args: fmt.Sprintf(`{"item_id":%q,"in_wash":true}`, shirtID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemInWash(mock.Anything, shirtID, true).Return(service.Item{ID: shirtID, InWash: true}, nil)
				env.items.EXPECT().GetItem(mock.Anything, shirtID).Return(service.Item{ID: shirtID, Name: "Oxford shirt", Category: "Tops", InWash: true}, nil)
				env.repairs.EXPECT().ListItemRepairs(mock.Anything, shirtID).Return(nil, nil)
			},
			wantJSON: []string{`"in_wash":true`, `"name":"Oxford shirt"`},
		},
		{
			name: "set in wash takes the item out", scopes: writeScope, tool: "set_in_wash", args: fmt.Sprintf(`{"item_id":%q,"in_wash":false}`, shirtID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemInWash(mock.Anything, shirtID, false).Return(service.Item{ID: shirtID}, nil)
				env.items.EXPECT().GetItem(mock.Anything, shirtID).Return(service.Item{ID: shirtID, Name: "Oxford shirt", Category: "Tops"}, nil)
				env.repairs.EXPECT().ListItemRepairs(mock.Anything, shirtID).Return(nil, nil)
			},
			wantNot: []string{`"in_wash"`},
		},
		{
			name: "set in wash on another user's item", scopes: writeScope, tool: "set_in_wash", args: fmt.Sprintf(`{"item_id":%q,"in_wash":true}`, strangerID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemInWash(mock.Anything, strangerID, true).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{name: "set in wash needs in_wash", scopes: writeScope, tool: "set_in_wash", args: fmt.Sprintf(`{"item_id":%q}`, shirtID), wantError: "in_wash"},
		{name: "set in wash with a bad id", scopes: writeScope, tool: "set_in_wash", args: `{"item_id":"x","in_wash":true}`, wantError: `"x" is not a valid id`},
	}

	runToolCases(t, userID, tests)
}
