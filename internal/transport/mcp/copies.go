package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/visual"
)

const copiesHelp = "Own several of the same thing (two identical shirts, four pairs of the same socks)? Keep them as copies under one name: " +
	"never number them like \"(1 of 4)\"."

type itemCopy struct {
	ID        string `json:"id"`
	WearCount int    `json:"wear_count"`
	InWash    bool   `json:"in_wash"`
	Archived  bool   `json:"archived"`
}

type addCopiesInput struct {
	ItemID string `json:"item_id" jsonschema:"UUID of the item you own more of"`
	Count  int    `json:"count" jsonschema:"how many more to add, 1-11; a copy group holds at most 12 active items"`
}

type groupCopiesInput struct {
	ItemIDs []string `json:"item_ids" jsonschema:"2 or more item UUIDs of one category; items already in copy groups bring their whole group"`
	Name    *string  `json:"name,omitempty" jsonschema:"optional new name for every item in the group, ≤255 chars"`
}

type groupCopiesOutput struct {
	CopyCount int    `json:"copy_count"`
	Items     []item `json:"items"`
}

type dismissInput struct {
	ItemID      string `json:"item_id" jsonschema:"UUID of the item"`
	OtherItemID string `json:"other_item_id" jsonschema:"UUID of the look-alike that is a different item"`
}

type dismissOutput struct {
	Dismissed bool `json:"dismissed"`
}

type duplicatesOutput struct {
	Pending bool   `json:"pending,omitempty" jsonschema:"true while the item's photo is still being indexed; ask again shortly"`
	Note    string `json:"note,omitempty"`
	Items   []item `json:"items"`
}

func (t *tools) registerCopies(srv *mcp.Server, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "add_item_copies", Annotations: write("Add item copies", false),
		Description: copiesHelp + " Add count more copies of an item you already have: they join its copy group with the same name and details. " +
			"Returns the item with copy_count and copies. Requires write access.",
	}, t.addItemCopies)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "group_items_as_copies", Annotations: &mcp.ToolAnnotations{
			Title: "Group items as copies", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: copiesHelp + " Merge 2 or more existing items of one category into one copy group, for example items added separately as \"(1 of 2)\" and \"(2 of 2)\". " +
			"Groups the items are already in merge too. With name, every item in the group is renamed and the old names are not kept, so this can't be undone. Wears and washes stay on each item. Requires write access.",
	}, t.groupItemsAsCopies)
}

func (t *tools) registerDuplicates(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "find_duplicates", Annotations: readOnly,
		Description: "Find items in the same category whose photos look like the same garment as this one, each with a cosine `score`. " +
			"The item's own copies and look-alikes dismissed with dismiss_duplicate are left out. " +
			"If a hit is the same thing, use group_items_as_copies; if it is a different item, use dismiss_duplicate.",
	}, t.findDuplicates)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "dismiss_duplicate", Annotations: write("Dismiss duplicate", true),
		Description: "Record that two look-alike items are different things, so they are never suggested as duplicates again. Requires write access.",
	}, t.dismissDuplicate)
}

func (t *tools) addItemCopies(ctx context.Context, _ *mcp.CallToolRequest, in addCopiesInput) (*mcp.CallToolResult, item, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, item{}, err
	}
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, item{}, err
	}
	if in.Count < 1 || in.Count >= service.MaxCopies {
		return nil, item{}, fmt.Errorf("%w: count must be 1 to %d", errInvalidInput, service.MaxCopies-1)
	}
	user := identity.MustGetFromContext(ctx)
	if _, err := t.items.AddItemCopies(ctx, service.AddItemCopiesInput{UserID: user.UserID, ItemID: id, Count: in.Count}); err != nil {
		return nil, item{}, t.toolError(ctx, "add_item_copies", err)
	}
	return t.itemDetail(ctx, "add_item_copies", id)
}

func (t *tools) groupItemsAsCopies(ctx context.Context, _ *mcp.CallToolRequest, in groupCopiesInput) (*mcp.CallToolResult, groupCopiesOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, groupCopiesOutput{}, err
	}
	if len(in.ItemIDs) < 2 {
		return nil, groupCopiesOutput{}, fmt.Errorf("%w: item_ids needs at least 2 items", errInvalidInput)
	}
	ids := make([]uuid.UUID, len(in.ItemIDs))
	for i, raw := range in.ItemIDs {
		id, err := parseID(raw)
		if err != nil {
			return nil, groupCopiesOutput{}, err
		}
		ids[i] = id
	}
	name := ""
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if len([]rune(name)) > 255 {
			return nil, groupCopiesOutput{}, fmt.Errorf("%w: name must be at most 255 characters", errInvalidInput)
		}
	}
	copies, err := t.items.GroupItemsAsCopies(ctx, service.GroupCopiesInput{ItemIDs: ids, Name: name})
	if err != nil {
		return nil, groupCopiesOutput{}, t.toolError(ctx, "group_items_as_copies", err)
	}
	out := groupCopiesOutput{Items: make([]item, len(copies))}
	for i, c := range copies {
		out.Items[i] = toItem(c, false)
		if !c.Archived {
			out.CopyCount++
		}
	}
	for i := range out.Items {
		out.Items[i].CopyCount = out.CopyCount
	}
	return nil, out, nil
}

func (t *tools) findDuplicates(ctx context.Context, _ *mcp.CallToolRequest, in findSimilarInput) (*mcp.CallToolResult, duplicatesOutput, error) {
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, duplicatesOutput{}, err
	}
	state, err := t.visual.Duplicates(ctx, id)
	if err != nil {
		return nil, duplicatesOutput{}, t.toolError(ctx, "find_duplicates", err)
	}
	if state.Pending {
		return nil, duplicatesOutput{Pending: true, Note: "The item's photo is still being indexed, or it has no photo yet. Ask again in a minute.", Items: []item{}}, nil
	}
	return nil, duplicatesOutput{Items: hitsOutput(state.Hits, visualLimit(in.Limit), "").Items}, nil
}

func (t *tools) dismissDuplicate(ctx context.Context, _ *mcp.CallToolRequest, in dismissInput) (*mcp.CallToolResult, dismissOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, dismissOutput{}, err
	}
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, dismissOutput{}, err
	}
	other, err := parseID(in.OtherItemID)
	if err != nil {
		return nil, dismissOutput{}, err
	}
	if err := t.visual.DismissDuplicate(ctx, visual.DismissInput{ItemID: id, OtherItemID: other}); err != nil {
		return nil, dismissOutput{}, t.toolError(ctx, "dismiss_duplicate", err)
	}
	return nil, dismissOutput{Dismissed: true}, nil
}

func (t *tools) attachCopies(ctx context.Context, out *item, it service.Item) error {
	out.CopyCount = 1
	if it.GroupID == nil {
		return nil
	}
	copies, err := t.items.ListCopies(ctx, it.GroupID)
	if err != nil {
		return err
	}
	active := 0
	for _, c := range copies {
		if !c.Archived {
			active++
		}
		if c.ID != it.ID {
			out.Copies = append(out.Copies, itemCopy{ID: c.ID.String(), WearCount: c.WearCount, InWash: c.InWash, Archived: c.Archived})
		}
	}
	out.CopyCount = max(active, 1)
	return nil
}

func (t *tools) groupCopyCounts(ctx context.Context, found []service.Item) (map[uuid.UUID]int, error) {
	counts := make(map[uuid.UUID]int)
	if !slices.ContainsFunc(found, func(it service.Item) bool { return it.GroupID != nil }) {
		return counts, nil
	}
	owned, err := t.items.SearchItems(ctx, service.ItemFilter{})
	if err != nil {
		return nil, fmt.Errorf("failed to count copies: %w", err)
	}
	for _, it := range owned {
		if it.GroupID != nil {
			counts[*it.GroupID]++
		}
	}
	return counts, nil
}

func searchCopyCount(it service.Item, counts map[uuid.UUID]int) int {
	if it.GroupID == nil {
		return 1
	}
	return max(counts[*it.GroupID], 1)
}
