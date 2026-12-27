package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service"
)

type tasteProfileOutput struct {
	Bullets           []string `json:"bullets"`
	Pending           []string `json:"pending,omitempty" jsonschema:"new notes from the nightly refresh that the user has not accepted or dismissed in the app yet"`
	UsedInSuggestions bool     `json:"used_in_suggestions" jsonschema:"false when the user turned off Use my taste in suggestions in Settings"`
	SignalCount       int      `json:"signal_count" jsonschema:"swaps, skips, picks and ratings the last refresh was built from"`
	GeneratedAt       string   `json:"generated_at,omitempty"`
	EditedAt          string   `json:"edited_at,omitempty"`
}

type updateTasteProfileInput struct {
	Bullets []string `json:"bullets" jsonschema:"the full set of taste notes, one short sentence each, replacing the current notes; an empty list clears them"`
}

func (t *tools) registerTaste(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	if t.taste == nil {
		return
	}
	const use = "Threads adds these notes to Ask chats, AI outfit suggestions, trip plans and gap rankings unless used_in_suggestions is false."
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_taste_profile", Annotations: readOnly,
		Description: fmt.Sprintf("Get the user's taste notes: short sentences about their style, built nightly from swaps, skips, picks and ratings and editable by the user. %s", use),
	}, t.getTasteProfile)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_taste_profile", Annotations: write("Update taste profile", true),
		Description: fmt.Sprintf("Replace the user's taste notes with the given bullets (at most %d characters in total). Later nightly refreshes become pending suggestions instead of overwriting them. %s Requires write access.", service.MaxTasteSummaryLen, use),
	}, t.updateTasteProfile)
}

func (t *tools) getTasteProfile(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, tasteProfileOutput, error) {
	view, err := t.taste.Profile(ctx)
	if err != nil {
		return nil, tasteProfileOutput{}, t.toolError(ctx, "get_taste_profile", err)
	}
	return nil, toTasteProfile(view), nil
}

func (t *tools) updateTasteProfile(ctx context.Context, _ *mcp.CallToolRequest, in updateTasteProfileInput) (*mcp.CallToolResult, tasteProfileOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tasteProfileOutput{}, err
	}
	summary := service.TasteSummary(service.TasteBullets(strings.Join(in.Bullets, "\n")))
	if utf8.RuneCountInString(summary) > service.MaxTasteSummaryLen {
		return nil, tasteProfileOutput{}, fmt.Errorf("%w: taste notes must be at most %d characters", errInvalidInput, service.MaxTasteSummaryLen)
	}
	if _, err := t.taste.SaveSummary(ctx, summary); err != nil {
		return nil, tasteProfileOutput{}, t.toolError(ctx, "update_taste_profile", err)
	}
	view, err := t.taste.Profile(ctx)
	if err != nil {
		return nil, tasteProfileOutput{}, t.toolError(ctx, "update_taste_profile", err)
	}
	return nil, toTasteProfile(view), nil
}

func toTasteProfile(view service.TasteProfileView) tasteProfileOutput {
	out := tasteProfileOutput{
		Bullets:           service.TasteBullets(view.Profile.Summary),
		Pending:           service.TasteBullets(view.Profile.PendingSummary),
		UsedInSuggestions: view.Enabled,
		SignalCount:       view.Profile.SignalCount,
		GeneratedAt:       formatTasteTime(view.Profile.GeneratedAt),
		EditedAt:          formatTasteTime(view.Profile.EditedAt),
	}
	if out.Bullets == nil {
		out.Bullets = []string{}
	}
	return out
}

func formatTasteTime(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}
