package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service"
	"gothreads/internal/service/visual"
)

const (
	maxImageSearchBytes = 700 << 10
	maxVisualLimit      = 8
	matchKeyword        = "keyword"
	matchLooksLike      = "looks_like"
	looksLikeMinQuery   = 3
)

var errImageTooLarge = errors.New("image too large: downscale to under 700 KB")

type VisualSearch interface {
	Similar(ctx context.Context, itemID uuid.UUID) ([]visual.Hit, error)
	SearchText(ctx context.Context, in visual.SearchTextInput) ([]visual.Hit, error)
	SearchPhoto(ctx context.Context, image []byte) ([]visual.HitGroup, error)
	Duplicates(ctx context.Context, itemID uuid.UUID) (visual.DuplicateState, error)
	DismissDuplicate(ctx context.Context, in visual.DismissInput) error
}

type findSimilarInput struct {
	ItemID string `json:"item_id" jsonschema:"UUID of the item to find look-alikes of"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max results, default and max 8"`
}

type imageSearchInput struct {
	ImageBase64 string `json:"image_base64" jsonschema:"JPEG, PNG or WebP photo, base64-encoded, at most 700 KB decoded"`
	Limit       int    `json:"limit,omitempty" jsonschema:"max results, default and max 8"`
}

func (t *tools) registerVisual(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	if t.visual == nil {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "find_similar_items", Annotations: readOnly,
		Description: "Find wardrobe items whose photos look like the given item, most similar first, each with a cosine `score`. " +
			"The item's own copies are left out, and another copy group shows once with its copy_count.",
	}, t.findSimilarItems)
	t.registerDuplicates(srv, readOnly, write)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "search_items_by_image", Annotations: readOnly,
		Description: "Find wardrobe items that look like a photo (JPEG, PNG or WebP, at most 700 KB decoded; downscale larger photos first). Each hit has a cosine `score`.",
	}, t.searchItemsByImage)
}

func (t *tools) findSimilarItems(ctx context.Context, _ *mcp.CallToolRequest, in findSimilarInput) (*mcp.CallToolResult, itemsOutput, error) {
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, itemsOutput{}, err
	}
	hits, err := t.visual.Similar(ctx, id)
	if err != nil {
		return nil, itemsOutput{}, t.toolError(ctx, "find_similar_items", err)
	}
	return nil, hitsOutput(hits, visualLimit(in.Limit), ""), nil
}

func (t *tools) searchItemsByImage(ctx context.Context, _ *mcp.CallToolRequest, in imageSearchInput) (*mcp.CallToolResult, itemsOutput, error) {
	image, err := decodeSearchImage(in.ImageBase64)
	if err != nil {
		return nil, itemsOutput{}, err
	}
	groups, err := t.visual.SearchPhoto(ctx, image)
	if err != nil {
		return nil, itemsOutput{}, t.toolError(ctx, "search_items_by_image", err)
	}
	var hits []visual.Hit
	for _, g := range groups {
		hits = append(hits, g.Hits...)
	}
	return nil, hitsOutput(hits, visualLimit(in.Limit), ""), nil
}

func base64Payload(raw string) string {
	if _, data, ok := strings.Cut(raw, ";base64,"); ok {
		raw = data
	}
	return strings.TrimSpace(raw)
}

func decodeSearchImage(raw string) ([]byte, error) {
	raw = base64Payload(raw)
	if base64.StdEncoding.DecodedLen(len(raw)) > maxImageSearchBytes+3 {
		return nil, fmt.Errorf("%w: %w", errInvalidInput, errImageTooLarge)
	}
	image, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: image_base64 is not valid base64", errInvalidInput)
	}
	if len(image) > maxImageSearchBytes {
		return nil, fmt.Errorf("%w: %w", errInvalidInput, errImageTooLarge)
	}
	switch http.DetectContentType(image) {
	case "image/jpeg", "image/png", "image/webp":
		return image, nil
	default:
		return nil, fmt.Errorf("%w: image must be JPEG, PNG or WebP", errInvalidInput)
	}
}

// looksLike appends semantic hits after the keyword ones, only for a plain text query.
func (t *tools) looksLike(ctx context.Context, in searchItemsInput, found []service.Item, room int) []item {
	query := strings.TrimSpace(in.Query)
	if t.visual == nil || room <= 0 || len([]rune(query)) < looksLikeMinQuery || in.Archived ||
		in.Brand != "" || in.Color != "" || in.Swatch != "" || in.Season != "" || in.Formality != "" || in.Favourite || len(in.Missing) > 0 {
		return nil
	}
	exclude := make(map[uuid.UUID]bool, len(found))
	for _, it := range found {
		exclude[it.ID] = true
	}
	hits, err := t.visual.SearchText(ctx, visual.SearchTextInput{Query: query, Exclude: exclude})
	if err != nil {
		t.logger.WarnContext(ctx, "failed to add looks-like hits to search_items", "error", err)
		return nil
	}
	var filtered []visual.Hit
	for _, hit := range hits {
		if in.Category == "" || strings.EqualFold(hit.Item.Category, in.Category) {
			filtered = append(filtered, hit)
		}
	}
	return hitsOutput(filtered, room, matchLooksLike).Items
}

func hitsOutput(hits []visual.Hit, limit int, match string) itemsOutput {
	limited := hits[:min(len(hits), limit)]
	out := itemsOutput{Items: make([]item, len(limited)), Total: len(hits)}
	for i, hit := range limited {
		out.Items[i] = toItem(hit.Item, false)
		out.Items[i].Match = match
		score := hit.Score
		out.Items[i].Score = &score
	}
	return out
}

func visualLimit(limit int) int {
	if limit <= 0 || limit > maxVisualLimit {
		return maxVisualLimit
	}
	return limit
}
