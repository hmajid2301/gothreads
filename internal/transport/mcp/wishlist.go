package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service"
)

func (t *tools) registerWishlist(srv *mcp.Server, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_wishlist", Annotations: write("Update wishlist entry", true),
		Description: "Edit a wishlist entry. Only the fields you send change; an empty string clears one and an empty size object clears the size. Requires write access.",
	}, t.updateWishlist)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_wishlist",
		Annotations: &mcp.ToolAnnotations{
			Title: "Delete wishlist entry", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: "Delete a wishlist entry with its links and photos. Requires write access.",
	}, t.deleteWishlist)
}

type sizeInput struct {
	System string `json:"system,omitempty" jsonschema:"uk, eu, us, cm, letter, chest, uk_dress, uk_tailored, eu_tailored, waist_leg, one_size or other; empty clears the size"`
	Value  string `json:"value,omitempty" jsonschema:"e.g. 9, M, 40R, 32/32"`
}

func (s *sizeInput) size() *service.Size {
	if s == nil || strings.TrimSpace(s.System) == "" {
		return nil
	}
	return &service.Size{System: service.SizeSystem(strings.ToLower(strings.TrimSpace(s.System))), Value: s.Value}
}

type updateWishlistInput struct {
	ID        string     `json:"id" jsonschema:"UUID of the wishlist entry"`
	Name      *string    `json:"name,omitempty" jsonschema:"≤200 chars; cannot be empty"`
	Notes     *string    `json:"notes,omitempty" jsonschema:"≤2000 chars; empty string clears"`
	Brand     *string    `json:"brand,omitempty" jsonschema:"≤100 chars; empty string clears"`
	Category  *string    `json:"category,omitempty" jsonschema:"Tops, Bottoms, Shoes, Outerwear, Accessories or Dresses; empty string clears"`
	Swatch    *string    `json:"swatch,omitempty" jsonschema:"colour swatch: Beige, Black, Blue, Brown, Burgundy, Green, Grey, Light blue, Navy, Orange, Pattern, Pink, Purple, Red, Stripes, White or Yellow; empty string clears"`
	Formality *string    `json:"formality,omitempty" jsonschema:"casual, smart_casual, smart or formal; empty string clears"`
	Size      *sizeInput `json:"size,omitempty" jsonschema:"size in a system the category uses; needs a category"`
}

func (t *tools) updateWishlist(ctx context.Context, _ *mcp.CallToolRequest, in updateWishlistInput) (*mcp.CallToolResult, want, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, want{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, want{}, err
	}
	if in.empty() {
		return nil, want{}, fmt.Errorf("%w: send at least one field to change", errInvalidInput)
	}
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return nil, want{}, fmt.Errorf("%w: name can't be empty", errInvalidInput)
		}
		in.Name = &trimmed
	}
	if tooLong(in.Name, 200) || tooLong(in.Notes, 2000) || tooLong(in.Brand, 100) {
		return nil, want{}, fmt.Errorf("%w: field too long", errInvalidInput)
	}
	var category, swatch, level *string
	if in.Category != nil {
		c, err := optionalCategory(*in.Category)
		if err != nil {
			return nil, want{}, err
		}
		category = &c
	}
	if in.Swatch != nil {
		s, err := optionalSwatch(*in.Swatch)
		if err != nil {
			return nil, want{}, err
		}
		swatch = &s
	}
	if in.Formality != nil {
		f, err := optionalFormality(*in.Formality, false)
		if err != nil {
			return nil, want{}, err
		}
		level = &f
	}

	current, err := t.wantsW.GetWant(ctx, id)
	if err != nil {
		return nil, want{}, t.toolError(ctx, "update_wishlist", err)
	}
	update := service.UpdateWantInput{
		ID: id, Name: current.Name, Notes: current.Notes, Brand: current.Brand, Category: current.Category,
		Swatch: current.Swatch, Formality: current.Formality, Size: current.Size,
	}
	// The store swaps a product's shop link when URL differs, so resend the current one.
	if current.Kind == service.WantProduct && len(current.Links) > 0 {
		update.URL = current.Links[0].URL
	}
	overlay(&update.Name, in.Name)
	overlay(&update.Notes, in.Notes)
	overlay(&update.Brand, in.Brand)
	overlay(&update.Category, category)
	overlay(&update.Swatch, swatch)
	overlay(&update.Formality, level)
	if in.Size != nil {
		update.Size = in.Size.size()
	}
	if err := t.wantsW.UpdateWant(ctx, update); err != nil {
		return nil, want{}, t.toolError(ctx, "update_wishlist", err)
	}
	updated, err := t.wantsW.GetWant(ctx, id)
	if err != nil {
		return nil, want{}, t.toolError(ctx, "update_wishlist", err)
	}
	return nil, toWant(updated), nil
}

func (in updateWishlistInput) empty() bool {
	return in.Name == nil && in.Notes == nil && in.Brand == nil && in.Category == nil && in.Swatch == nil && in.Formality == nil && in.Size == nil
}

func (t *tools) deleteWishlist(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if err := t.wantsW.DeleteWant(ctx, id); err != nil {
		return nil, okOutput{}, t.toolError(ctx, "delete_wishlist", err)
	}
	return nil, okOutput{OK: true}, nil
}

func overlay[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func tooLong(s *string, limit int) bool {
	return s != nil && len([]rune(*s)) > limit
}
