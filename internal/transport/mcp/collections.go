package mcp

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

type CollectionService interface {
	List(ctx context.Context, season string) ([]service.Collection, error)
	Get(ctx context.Context, id uuid.UUID) (service.CollectionDetail, error)
	Create(ctx context.Context, in service.CreateCollectionInput) (service.Collection, error)
	AddItems(ctx context.Context, id uuid.UUID, itemIDs []uuid.UUID) (int, error)
	RemoveItem(ctx context.Context, id, itemID uuid.UUID) error
	Delete(ctx context.Context, id uuid.UUID) error
}

type collection struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Season      string `json:"season,omitempty"`
	Target      *int   `json:"target,omitempty"`
	ActiveCount int    `json:"active_count"`
}

type collectionRejections struct {
	Season    int `json:"season"`
	Formality int `json:"formality"`
	Pattern   int `json:"pattern"`
	Colour    int `json:"colour"`
}

type collectionCount struct {
	Valid    int                  `json:"valid"`
	Good     int                  `json:"good"`
	OK       int                  `json:"ok"`
	Capped   bool                 `json:"capped"`
	Layers   int                  `json:"layers"`
	Rejected collectionRejections `json:"rejected"`
}

type collectionItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Slot     string `json:"slot"`
	Archived bool   `json:"archived"`
	Draft    bool   `json:"draft"`
}

type collectionDetail struct {
	collection
	Count collectionCount  `json:"count"`
	Items []collectionItem `json:"items"`
}

type collectionsOutput struct {
	Collections []collection `json:"collections"`
}

type collectionIDInput struct {
	CollectionID string `json:"collection_id" jsonschema:"collection UUID"`
}

type createCollectionInput struct {
	Name        string   `json:"name" jsonschema:"1 to 60 chars, unique ignoring case"`
	Description string   `json:"description,omitempty" jsonschema:"up to 500 chars"`
	Season      string   `json:"season,omitempty" jsonschema:"spring, summer, autumn or winter; a label only"`
	Target      *int     `json:"target,omitempty" jsonschema:"target size, 1 to 200"`
	ItemIDs     []string `json:"item_ids,omitempty" jsonschema:"item UUIDs to start with"`
}

type addToCollectionInput struct {
	CollectionID string   `json:"collection_id" jsonschema:"collection UUID"`
	ItemIDs      []string `json:"item_ids" jsonschema:"item UUIDs; items already in the collection are skipped"`
}

type addToCollectionOutput struct {
	Added int `json:"added"`
}

type removeFromCollectionInput struct {
	CollectionID string `json:"collection_id" jsonschema:"collection UUID"`
	ItemID       string `json:"item_id" jsonschema:"item UUID"`
}

func (t *tools) registerCollections(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	if t.collections == nil {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_collections", Annotations: readOnly,
		Description: "List the user's collections (capsules and item sets) with how many active items each has.",
	}, t.listCollections)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_collection", Annotations: readOnly,
		Description: "Get one collection with its items (slot, archived, draft) and how many valid outfits its active items make, with rejections by rule.",
	}, t.getCollection)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_collection", Annotations: write("Create collection", false),
		Description: "Create a collection, optionally starting with some items. Requires write access.",
	}, t.createCollection)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "add_to_collection", Annotations: write("Add to collection", true),
		Description: "Add items to a collection. Items already in it are skipped. Returns how many were added. Requires write access.",
	}, t.addToCollection)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "remove_from_collection", Annotations: write("Remove from collection", true),
		Description: "Remove one item from a collection. The item itself stays in the wardrobe. Requires write access.",
	}, t.removeFromCollection)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_collection",
		Annotations: &mcp.ToolAnnotations{
			Title: "Delete collection", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: "Delete a collection and its share links. Only the collection goes: its items and any outfits are never deleted. Requires write access.",
	}, t.deleteCollection)
}

func (t *tools) listCollections(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, collectionsOutput, error) {
	found, err := t.collections.List(ctx, "")
	if err != nil {
		return nil, collectionsOutput{}, t.toolError(ctx, "list_collections", err)
	}
	out := collectionsOutput{Collections: make([]collection, len(found))}
	for i, c := range found {
		out.Collections[i] = toCollection(c)
	}
	return nil, out, nil
}

func (t *tools) getCollection(ctx context.Context, _ *mcp.CallToolRequest, in collectionIDInput) (*mcp.CallToolResult, collectionDetail, error) {
	id, err := parseID(in.CollectionID)
	if err != nil {
		return nil, collectionDetail{}, err
	}
	d, err := t.collections.Get(ctx, id)
	if err != nil {
		return nil, collectionDetail{}, t.toolError(ctx, "get_collection", err)
	}
	out := collectionDetail{
		collection: toCollection(d.Collection),
		Count: collectionCount{
			Valid: d.Count.Valid, Good: d.Count.Good, OK: d.Count.OK, Capped: d.Count.Capped, Layers: d.Count.Layers,
			Rejected: collectionRejections{
				Season: d.Count.Rejected.Season, Formality: d.Count.Rejected.Formality, Pattern: d.Count.Rejected.Pattern, Colour: d.Count.Rejected.Colour,
			},
		},
		Items: []collectionItem{},
	}
	for _, g := range d.Groups {
		for _, item := range g.Items {
			out.Items = append(out.Items, toCollectionItem(item))
		}
	}
	for _, item := range d.Archived {
		out.Items = append(out.Items, toCollectionItem(item))
	}
	return nil, out, nil
}

func (t *tools) createCollection(ctx context.Context, _ *mcp.CallToolRequest, in createCollectionInput) (*mcp.CallToolResult, collection, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, collection{}, err
	}
	ids, err := parseIDs(in.ItemIDs)
	if err != nil {
		return nil, collection{}, err
	}
	user := identity.GetFromContext(ctx)
	c, err := t.collections.Create(ctx, service.CreateCollectionInput{
		UserID: user.UserID, Name: in.Name, Description: in.Description, Season: in.Season, Target: in.Target, ItemIDs: ids,
	})
	if err != nil {
		return nil, collection{}, t.toolError(ctx, "create_collection", err)
	}
	return nil, toCollection(c), nil
}

func (t *tools) addToCollection(ctx context.Context, _ *mcp.CallToolRequest, in addToCollectionInput) (*mcp.CallToolResult, addToCollectionOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, addToCollectionOutput{}, err
	}
	id, err := parseID(in.CollectionID)
	if err != nil {
		return nil, addToCollectionOutput{}, err
	}
	ids, err := parseIDs(in.ItemIDs)
	if err != nil {
		return nil, addToCollectionOutput{}, err
	}
	if len(ids) == 0 || len(ids) > service.MaxBulkItems {
		return nil, addToCollectionOutput{}, fmt.Errorf("%w: item_ids needs 1 to %d ids", errInvalidInput, service.MaxBulkItems)
	}
	n, err := t.collections.AddItems(ctx, id, ids)
	if err != nil {
		return nil, addToCollectionOutput{}, t.toolError(ctx, "add_to_collection", err)
	}
	return nil, addToCollectionOutput{Added: n}, nil
}

func (t *tools) removeFromCollection(ctx context.Context, _ *mcp.CallToolRequest, in removeFromCollectionInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.CollectionID)
	if err != nil {
		return nil, okOutput{}, err
	}
	itemID, err := parseID(in.ItemID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if err := t.collections.RemoveItem(ctx, id, itemID); err != nil {
		return nil, okOutput{}, t.toolError(ctx, "remove_from_collection", err)
	}
	return nil, okOutput{OK: true}, nil
}

func (t *tools) deleteCollection(ctx context.Context, _ *mcp.CallToolRequest, in collectionIDInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.CollectionID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if err := t.collections.Delete(ctx, id); err != nil {
		return nil, okOutput{}, t.toolError(ctx, "delete_collection", err)
	}
	return nil, okOutput{OK: true}, nil
}

func toCollection(c service.Collection) collection {
	return collection{ID: c.ID.String(), Name: c.Name, Description: c.Description, Season: c.Season, Target: c.Target, ActiveCount: c.Active}
}

func toCollectionItem(item service.Item) collectionItem {
	return collectionItem{
		ID: item.ID.String(), Name: item.Name, Category: item.Category, Slot: service.SlotLabel(item), Archived: item.Archived, Draft: item.IsDraft,
	}
}

func parseIDs(raw []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := parseID(s)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}
