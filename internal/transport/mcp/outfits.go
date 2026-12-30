package mcp

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service"
)

const (
	maxOutfitItems       = 30
	maxOutfitName        = 255
	maxOutfitDescription = 1000
)

type updateOutfitInput struct {
	ID          string    `json:"id" jsonschema:"UUID of the outfit"`
	Name        *string   `json:"name,omitempty" jsonschema:"≤255 chars; cannot be empty"`
	Description *string   `json:"description,omitempty" jsonschema:"≤1000 chars; empty string clears"`
	Tags        *[]string `json:"tags,omitempty" jsonschema:"replaces the tags; an empty list clears them"`
	Seasons     *[]string `json:"seasons,omitempty" jsonschema:"replaces the seasons with a subset of spring, summer, autumn, winter; an empty list clears them"`
	ItemIDs     *[]string `json:"item_ids,omitempty" jsonschema:"replaces the items with 1 to 30 item UUIDs, in order"`
}

func (in updateOutfitInput) empty() bool {
	return in.Name == nil && in.Description == nil && in.Tags == nil && in.Seasons == nil && in.ItemIDs == nil
}

func (t *tools) updateOutfit(ctx context.Context, _ *mcp.CallToolRequest, in updateOutfitInput) (*mcp.CallToolResult, outfit, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, outfit{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, outfit{}, err
	}
	if in.empty() {
		return nil, outfit{}, fmt.Errorf("%w: send at least one field to change", errInvalidInput)
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		switch {
		case name == "":
			return nil, outfit{}, fmt.Errorf("%w: name can't be empty", errInvalidInput)
		case utf8.RuneCountInString(name) > maxOutfitName:
			return nil, outfit{}, fmt.Errorf("%w: name must be at most %d characters", errInvalidInput, maxOutfitName)
		}
		in.Name = &name
	}
	if in.Description != nil && utf8.RuneCountInString(*in.Description) > maxOutfitDescription {
		return nil, outfit{}, fmt.Errorf("%w: description must be at most %d characters", errInvalidInput, maxOutfitDescription)
	}
	var seasons []string
	if in.Seasons != nil {
		if seasons, err = parseSeasons(*in.Seasons); err != nil {
			return nil, outfit{}, err
		}
	}
	var itemIDs []uuid.UUID
	if in.ItemIDs != nil {
		if itemIDs, err = t.outfitItemIDs(ctx, "update_outfit", *in.ItemIDs); err != nil {
			return nil, outfit{}, err
		}
	}

	current, err := t.outfits.GetOutfit(ctx, id)
	if err != nil {
		return nil, outfit{}, t.toolError(ctx, "update_outfit", err)
	}
	// UpdateOutfit names unnamed outfits after their items, so a draft would be renamed behind the user's back.
	if current.IsDraft {
		return nil, outfit{}, fmt.Errorf("%w: outfit is a draft; finish it in the outfit builder first", errInvalidInput)
	}
	merged := mergeOutfit(current, mergeOutfitInput{update: in, seasons: seasons, itemIDs: itemIDs})
	if _, err := t.outfits.UpdateOutfit(ctx, id, merged); err != nil {
		return nil, outfit{}, t.toolError(ctx, "update_outfit", err)
	}
	// UpdateOutfit's result has no wear stats, cover or photos, so read the outfit back like get_outfit.
	updated, err := t.outfits.GetOutfit(ctx, id)
	if err != nil {
		return nil, outfit{}, t.toolError(ctx, "update_outfit", err)
	}
	return nil, toOutfit(updated), nil
}

type mergeOutfitInput struct {
	update  updateOutfitInput
	seasons []string
	itemIDs []uuid.UUID
}

func mergeOutfit(current service.Outfit, in mergeOutfitInput) service.CreateOutfitInput {
	out := service.CreateOutfitInput{
		Name: current.Name, Description: current.Description, Tags: current.Tags, Seasons: current.Seasons,
		ItemIDs: make([]uuid.UUID, len(current.Items)),
	}
	for i, it := range current.Items {
		out.ItemIDs[i] = it.ID
	}
	if in.update.Name != nil {
		out.Name = *in.update.Name
	}
	if in.update.Description != nil {
		out.Description = *in.update.Description
	}
	if in.update.Tags != nil {
		out.Tags = *in.update.Tags
	}
	if in.update.Seasons != nil {
		out.Seasons = in.seasons
	}
	if in.update.ItemIDs != nil {
		out.ItemIDs = in.itemIDs
	}
	return out
}

func (t *tools) outfitItemIDs(ctx context.Context, tool string, raw []string) ([]uuid.UUID, error) {
	if len(raw) == 0 || len(raw) > maxOutfitItems {
		return nil, fmt.Errorf("%w: an outfit needs between 1 and %d items", errInvalidInput, maxOutfitItems)
	}
	ids := make([]uuid.UUID, len(raw))
	for i, r := range raw {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	// Items are looked up under the caller's RLS context, so foreign IDs simply don't resolve.
	for _, id := range ids {
		if _, err := t.items.GetItem(ctx, id); err != nil {
			return nil, t.toolError(ctx, tool, err)
		}
	}
	return ids, nil
}

func parseSeasons(raw []string) ([]string, error) {
	seasons := make([]string, 0, len(raw))
	for _, r := range raw {
		s, err := optionalSeason(r)
		if err != nil {
			return nil, err
		}
		seasons = append(seasons, s)
	}
	return seasons, nil
}

type deleteOutfitInput struct {
	ID string `json:"id" jsonschema:"UUID of the outfit"`
}

func (t *tools) deleteOutfit(ctx context.Context, _ *mcp.CallToolRequest, in deleteOutfitInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if err := t.outfits.DeleteOutfit(ctx, id); err != nil {
		return nil, okOutput{}, t.toolError(ctx, "delete_outfit", err)
	}
	return nil, okOutput{OK: true}, nil
}

type saveOutfitInput struct {
	ID   string `json:"id" jsonschema:"UUID of the outfit"`
	Name string `json:"name,omitempty" jsonschema:"new name; keeps the current one if omitted"`
}

func (t *tools) saveOutfit(ctx context.Context, _ *mcp.CallToolRequest, in saveOutfitInput) (*mcp.CallToolResult, outfit, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, outfit{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, outfit{}, err
	}
	if utf8.RuneCountInString(in.Name) > maxOutfitName {
		return nil, outfit{}, fmt.Errorf("%w: name must be at most %d characters", errInvalidInput, maxOutfitName)
	}
	if _, err := t.outfits.SaveOutfit(ctx, service.SaveOutfitInput{ID: id, Name: in.Name}); err != nil {
		return nil, outfit{}, t.toolError(ctx, "save_outfit", err)
	}
	saved, err := t.outfits.GetOutfit(ctx, id)
	if err != nil {
		return nil, outfit{}, t.toolError(ctx, "save_outfit", err)
	}
	return nil, toOutfit(saved), nil
}
