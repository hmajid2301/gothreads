package mcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

const maxWashItems = 50

func (t *tools) registerLaundry(srv *mcp.Server, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "mark_washed", Annotations: write("Mark items washed", false),
		Description: fmt.Sprintf("Mark items as washed today, the same as the Washed button in the app: each gets a wash logged, "+
			"its wears since wash reset to 0 and it is taken out of the wash. Copies each have their own wash state, so send the id of every copy that was washed. "+
			"Up to %d item ids per call. Returns one result per item in order: washed true, or an error such as item not found "+
			"(the other items are still washed). Requires write access.", maxWashItems),
	}, t.markWashed)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_in_wash", Annotations: write("Put item in or out of the wash", true),
		Description: "Put an item in the wash (in_wash true) or take it out (false), the same as the In the wash toggle in the app. " +
			"This doesn't log a wash or reset its wears: use mark_washed once it's clean, which also takes it out of the wash. " +
			"Only the item you name changes, not its copies. Returns the updated item. Requires write access.",
	}, t.setInWash)
}

type markWashedInput struct {
	ItemIDs []string `json:"item_ids" jsonschema:"UUIDs of the items that were washed, 1-50"`
}

type washResult struct {
	ItemID           string `json:"item_id"`
	Washed           bool   `json:"washed"`
	LaundryThreshold int    `json:"laundry_threshold,omitempty" jsonschema:"wears before the item is due a wash again"`
	Error            string `json:"error,omitempty"`
}

type markWashedOutput struct {
	Items []washResult `json:"items"`
}

func (t *tools) markWashed(ctx context.Context, _ *mcp.CallToolRequest, in markWashedInput) (*mcp.CallToolResult, markWashedOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, markWashedOutput{}, err
	}
	if len(in.ItemIDs) == 0 || len(in.ItemIDs) > maxWashItems {
		return nil, markWashedOutput{}, fmt.Errorf("%w: item_ids needs 1 to %d ids", errInvalidInput, maxWashItems)
	}
	ids := make([]uuid.UUID, 0, len(in.ItemIDs))
	seen := make(map[uuid.UUID]bool, len(in.ItemIDs))
	for _, raw := range in.ItemIDs {
		id, err := parseID(raw)
		if err != nil {
			return nil, markWashedOutput{}, err
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	ctx = clock.WithLocation(ctx, t.location(ctx))
	out := markWashedOutput{Items: make([]washResult, len(ids))}
	for i, id := range ids {
		out.Items[i].ItemID = id.String()
		laundry, err := t.wear.MarkWashed(ctx, id)
		switch {
		case errors.Is(err, service.ErrItemNotFound):
			out.Items[i].Error = service.ErrItemNotFound.Error()
		case err != nil:
			return nil, markWashedOutput{}, t.toolError(ctx, "mark_washed", err)
		default:
			out.Items[i].Washed, out.Items[i].LaundryThreshold = true, laundry.Threshold
		}
	}
	return nil, out, nil
}

type setInWashInput struct {
	ItemID string `json:"item_id" jsonschema:"UUID of the item"`
	InWash bool   `json:"in_wash" jsonschema:"true puts the item in the wash, false takes it out"`
}

func (t *tools) setInWash(ctx context.Context, _ *mcp.CallToolRequest, in setInWashInput) (*mcp.CallToolResult, item, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, item{}, err
	}
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, item{}, err
	}
	if _, err := t.items.SetItemInWash(ctx, id, in.InWash); err != nil {
		return nil, item{}, t.toolError(ctx, "set_in_wash", err)
	}
	return t.itemDetail(ctx, "set_in_wash", id)
}
