package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service/achievements"
)

type listAchievementsInput struct {
	Since string `json:"since,omitempty" jsonschema:"YYYY-MM-DD; only achievements earned on or after this day"`
	Kind  string `json:"kind,omitempty" jsonschema:"only this kind, e.g. first_wear or centurion"`
}

type achievementOut struct {
	Kind     string         `json:"kind"`
	RefKey   string         `json:"ref_key,omitempty"`
	ItemID   string         `json:"item_id,omitempty"`
	OutfitID string         `json:"outfit_id,omitempty"`
	TripID   string         `json:"trip_id,omitempty"`
	Payload  map[string]any `json:"payload,omitempty"`
	EarnedOn string         `json:"earned_on"`
	Seen     bool           `json:"seen"`
}

type achievementsOutput struct {
	Achievements []achievementOut `json:"achievements"`
}

func (t *tools) registerAchievements(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	if t.achievements == nil {
		return
	}
	kinds := make([]string, 0, len(achievements.Kinds()))
	for _, k := range achievements.Kinds() {
		kinds = append(kinds, string(k))
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_achievements", Annotations: readOnly,
		Description: fmt.Sprintf("List the stickers and milestones the user has earned from real wears, repairs, trips and calendar logs, newest first. "+
			"earned_on is the day it happened; seen is false until the user has looked at it in the app. Kinds: %s.", strings.Join(kinds, ", ")),
	}, t.listAchievements)
}

func (t *tools) listAchievements(ctx context.Context, _ *mcp.CallToolRequest, in listAchievementsInput) (*mcp.CallToolResult, achievementsOutput, error) {
	var since time.Time
	if in.Since != "" {
		d, err := parseDate(in.Since)
		if err != nil {
			return nil, achievementsOutput{}, err
		}
		since = d
	}
	kind := achievements.Kind(strings.TrimSpace(in.Kind))
	if kind != "" && !slices.Contains(achievements.Kinds(), kind) {
		return nil, achievementsOutput{}, fmt.Errorf("%w: unknown kind %q", errInvalidInput, in.Kind)
	}
	list, err := t.achievements.List(ctx, achievements.ListInput{Since: since, Kind: kind})
	if err != nil {
		return nil, achievementsOutput{}, t.toolError(ctx, "list_achievements", err)
	}
	out := achievementsOutput{Achievements: make([]achievementOut, len(list))}
	for i, a := range list {
		out.Achievements[i] = achievementOut{
			Kind: string(a.Kind), RefKey: a.RefKey, ItemID: optionalID(a.ItemID), OutfitID: optionalID(a.OutfitID), TripID: optionalID(a.TripID),
			Payload: a.Payload, EarnedOn: a.EarnedOn.Format(time.DateOnly), Seen: a.SeenAt != nil,
		}
	}
	return nil, out, nil
}

func optionalID(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}
