package mcp_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
)

func TestUnitMCPWears(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	wearID := uuid.Must(uuid.NewV7())
	olderID := uuid.Must(uuid.NewV7())
	shirt := service.Item{ID: itemID, Name: "Oxford shirt", Category: "Tops"}
	wears := []service.WearEvent{
		{ID: wearID, ItemID: itemID, WornOn: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Source: service.WearSourceCalendar, OutfitName: "Office", Occasions: []string{"Work"}},
		{ID: olderID, ItemID: itemID, WornOn: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Source: service.WearSourceManual},
	}
	deleteArgs := fmt.Sprintf(`{"item_id":%q,"wear_id":%q}`, itemID, wearID)

	tests := []toolCase{
		{
			name: "log wear returns the wear id", scopes: writeScope, tool: "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.wear.EXPECT().LogWear(mock.Anything, mock.Anything).Return(service.WearEvent{ID: wearID, WearCount: 4}, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"wear_id":%q`, wearID)},
		},
		{
			name: "list wears newest first with ids", tool: "list_item_wears", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(shirt, nil)
				env.wear.EXPECT().ListItemWear(mock.Anything, itemID).Return(wears, nil)
			},
			wantJSON: []string{fmt.Sprintf(
				`"wears":[{"id":%q,"occasions":["Work"],"outfit_name":"Office","source":"calendar","worn_on":"2026-12-17"},{"id":%q,"source":"manual","worn_on":"2026-12-02"}]`,
				wearID, olderID,
			), `"total":2`},
		},
		{
			name: "list wears honours the limit", tool: "list_item_wears", args: fmt.Sprintf(`{"item_id":%q,"limit":1}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(shirt, nil)
				env.wear.EXPECT().ListItemWear(mock.Anything, itemID).Return(wears, nil)
			},
			wantJSON: []string{wearID.String(), `"total":2`},
			wantNot:  []string{olderID.String()},
		},
		{
			name: "list wears of another user's item", tool: "list_item_wears", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{name: "list wears with a bad id", tool: "list_item_wears", args: `{"item_id":"x"}`, wantError: `"x" is not a valid id`},
		{name: "delete wear needs write", tool: "delete_wear", args: deleteArgs, wantError: "lacks the write scope"},
		{
			name: "delete wear returns the new totals", scopes: writeScope, tool: "delete_wear", args: deleteArgs,
			setup: func(env *testEnv) {
				env.wear.EXPECT().DeleteWear(mock.Anything, service.DeleteWearEventInput{ItemID: itemID, WearID: wearID}).
					Return(service.WearTotals{WearCount: 3, Laundry: service.Laundry{WearsSinceWash: 1}}, nil)
			},
			wantJSON: []string{fmt.Sprintf(`{"item_id":%q,"wear_count":3,"wears_since_wash":1}`, itemID)},
		},
		{
			name: "delete wear of another user or another item", scopes: writeScope, tool: "delete_wear", args: deleteArgs,
			setup: func(env *testEnv) {
				env.wear.EXPECT().DeleteWear(mock.Anything, mock.Anything).Return(service.WearTotals{}, service.ErrWearNotFound)
			},
			wantError: "wear event not found",
		},
		{name: "delete wear with a bad wear id", scopes: writeScope, tool: "delete_wear", args: fmt.Sprintf(`{"item_id":%q,"wear_id":"x"}`, itemID), wantError: `"x" is not a valid id`},
		{
			name: "delete wear hides internal errors", scopes: writeScope, tool: "delete_wear", args: deleteArgs,
			setup: func(env *testEnv) {
				env.wear.EXPECT().DeleteWear(mock.Anything, mock.Anything).Return(service.WearTotals{}, assert.AnError)
			},
			wantError: "failed to run delete_wear",
		},
	}

	runToolCases(t, userID, tests)
}
