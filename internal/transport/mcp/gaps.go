package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

const defaultGapsLimit = service.GapsShown

type outfitGap struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Slot        string   `json:"slot"`
	Swatch      string   `json:"swatch,omitempty"`
	Formality   string   `json:"formality"`
	NewOutfits  int      `json:"new_outfits"`
	AlsoWorksIn []string `json:"also_works_in,omitempty"`
	Wanted      bool     `json:"wanted"`
	Reason      string   `json:"reason,omitempty"`
}

type gapRanking struct {
	Stale    bool   `json:"stale"`
	RankedAt string `json:"ranked_at"`
}

type outfitGapsInput struct {
	CollectionID string `json:"collection_id,omitempty" jsonschema:"collection UUID; only its active members count as owned (default: the whole wardrobe)"`
	Limit        int    `json:"limit,omitempty" jsonschema:"rows to return, 1 to 20 (default 5)"`
}

type outfitGapsOutput struct {
	Gaps    []outfitGap `json:"gaps"`
	Ranking *gapRanking `json:"ranking,omitempty"`
}

func (t *tools) registerGaps(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	if t.gaps == nil {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_outfit_gaps", Annotations: readOnly,
		Description: "List the single pieces the user doesn't own that would unlock the most new outfits, best first. " +
			"Each row is a slot (tops, bottoms, shoes or dresses) and formality, with the best colour swatch, the new outfit count, " +
			"other swatches with the same count, and whether it is already on the wishlist. Includes the saved AI ranking's names " +
			"and whether it is out of date; this tool never starts an AI ranking. Pass collection_id to find the gaps in one collection.",
	}, t.getOutfitGaps)
}

func (t *tools) getOutfitGaps(ctx context.Context, _ *mcp.CallToolRequest, in outfitGapsInput) (*mcp.CallToolResult, outfitGapsOutput, error) {
	limit := in.Limit
	if limit == 0 {
		limit = defaultGapsLimit
	}
	if limit < 1 || limit > service.MaxGaps {
		return nil, outfitGapsOutput{}, fmt.Errorf("%w: limit must be between 1 and %d", errInvalidInput, service.MaxGaps)
	}
	scope := service.GapScope{UserID: identity.MustGetFromContext(ctx).UserID}
	if in.CollectionID != "" {
		id, err := parseID(in.CollectionID)
		if err != nil {
			return nil, outfitGapsOutput{}, err
		}
		scope.CollectionID = &id
	}
	result, err := t.gaps.Gaps(ctx, scope)
	if err != nil {
		return nil, outfitGapsOutput{}, t.toolError(ctx, "get_outfit_gaps", err)
	}
	out := outfitGapsOutput{Gaps: make([]outfitGap, 0, min(limit, len(result.Gaps)))}
	for _, g := range result.Gaps[:min(limit, len(result.Gaps))] {
		out.Gaps = append(out.Gaps, outfitGap{
			Key: g.Key, Name: g.Name, Slot: g.SlotNoun(), Swatch: g.Swatch, Formality: g.Formality,
			NewOutfits: g.NewOutfits, AlsoWorksIn: g.AlsoIn, Wanted: g.Wanted, Reason: g.Reason,
		})
	}
	if at := result.Ranking.RankedAt; at != nil {
		out.Ranking = &gapRanking{Stale: result.Ranking.Stale, RankedAt: at.UTC().Format(time.RFC3339)}
	}
	return nil, out, nil
}

func (t *tools) wantOutfits(ctx context.Context, w *want, source service.Want) error {
	if t.gaps == nil {
		return nil
	}
	outfits, ok, err := t.gaps.WantNewOutfits(ctx, source)
	if err != nil || !ok {
		return err
	}
	w.NewOutfits, w.NewOutfitsUpperBound = &outfits.NewOutfits, outfits.UpperBound
	return nil
}
