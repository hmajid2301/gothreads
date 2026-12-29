package mcp

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service"
)

func (t *tools) registerWears(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_item_wears", Annotations: readOnly,
		Description: "List the days an item was worn, newest first, with each wear's id (for delete_wear), " +
			"its source (manual from log_wear or the app, or calendar from a worn outfit) and the outfit and occasions for calendar wears. " +
			"Returns up to `limit` wears (default 50) and total, how many wears are logged (several on one day count once in wear_count).",
	}, t.listItemWears)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_wear",
		Annotations: &mcp.ToolAnnotations{
			Title: "Delete wear", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: "Permanently remove one wear from an item's history, like the remove button on the item's wear history in the app. This can't be undone: " +
			"log_wear can add the day back, but not its link to a calendar outfit. Take wear_id from list_item_wears or log_wear. " +
			"The item's wear count drops by one unless it has another wear on the same day, and its wears since wash drop too unless it was washed after that wear. " +
			"A calendar outfit the wear came from stays on the calendar. Returns the item's new wear_count and wears_since_wash. Requires write access.",
	}, t.deleteWear)
}

type listItemWearsInput struct {
	ItemID string `json:"item_id" jsonschema:"UUID of the item"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max results, default 50, max 200"`
}

type wear struct {
	ID         string   `json:"id"`
	WornOn     string   `json:"worn_on"`
	Source     string   `json:"source" jsonschema:"manual or calendar"`
	OutfitName string   `json:"outfit_name,omitempty"`
	Occasions  []string `json:"occasions,omitempty"`
}

type itemWearsOutput struct {
	ItemID string `json:"item_id"`
	Wears  []wear `json:"wears"`
	Total  int    `json:"total"`
}

func (t *tools) listItemWears(ctx context.Context, _ *mcp.CallToolRequest, in listItemWearsInput) (*mcp.CallToolResult, itemWearsOutput, error) {
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, itemWearsOutput{}, err
	}
	if _, err := t.items.GetItem(ctx, id); err != nil {
		return nil, itemWearsOutput{}, t.toolError(ctx, "list_item_wears", err)
	}
	events, err := t.wear.ListItemWear(ctx, id)
	if err != nil {
		return nil, itemWearsOutput{}, t.toolError(ctx, "list_item_wears", err)
	}
	limited := events[:min(len(events), clampLimit(in.Limit))]
	out := itemWearsOutput{ItemID: id.String(), Wears: make([]wear, len(limited)), Total: len(events)}
	for i, e := range limited {
		out.Wears[i] = wear{
			ID: e.ID.String(), WornOn: e.WornOn.Format(time.DateOnly), Source: string(e.Source), OutfitName: e.OutfitName, Occasions: e.Occasions,
		}
	}
	return nil, out, nil
}

type deleteWearInput struct {
	ItemID string `json:"item_id" jsonschema:"UUID of the item the wear belongs to"`
	WearID string `json:"wear_id" jsonschema:"UUID of the wear from list_item_wears or log_wear"`
}

type deleteWearOutput struct {
	ItemID         string `json:"item_id"`
	WearCount      int    `json:"wear_count"`
	WearsSinceWash int    `json:"wears_since_wash"`
}

func (t *tools) deleteWear(ctx context.Context, _ *mcp.CallToolRequest, in deleteWearInput) (*mcp.CallToolResult, deleteWearOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, deleteWearOutput{}, err
	}
	itemID, err := parseID(in.ItemID)
	if err != nil {
		return nil, deleteWearOutput{}, err
	}
	wearID, err := parseID(in.WearID)
	if err != nil {
		return nil, deleteWearOutput{}, err
	}
	totals, err := t.wear.DeleteWear(ctx, service.DeleteWearEventInput{ItemID: itemID, WearID: wearID})
	if err != nil {
		return nil, deleteWearOutput{}, t.toolError(ctx, "delete_wear", err)
	}
	return nil, deleteWearOutput{ItemID: itemID.String(), WearCount: totals.WearCount, WearsSinceWash: totals.Laundry.WearsSinceWash}, nil
}
