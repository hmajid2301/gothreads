package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type insight struct {
	Key         string `json:"key"`
	Rule        string `json:"rule"`
	Headline    string `json:"headline"`
	Evidence    string `json:"evidence"`
	ActionLabel string `json:"action_label,omitempty"`
	ActionHref  string `json:"action_href,omitempty"`
}

type insightsOutput struct {
	Insights []insight `json:"insights"`
}

func (t *tools) registerInsights(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	if t.insights == nil {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_insights", Annotations: readOnly,
		Description: "List what's worth a look in the wardrobe this week, the same cards as the Insights inbox, most urgent first: " +
			"cold_snap, stuck_wash, repair_due, high_cpw, never_worn and spend_spike, at most 2 per rule and 7 in total. " +
			"Cards the user marked done, snoozed or dismissed are left out. action_href is a path in the web app when the action is a link.",
	}, t.listInsights)
}

func (t *tools) listInsights(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, insightsOutput, error) {
	view, err := t.insights.Inbox(ctx)
	if err != nil {
		return nil, insightsOutput{}, t.toolError(ctx, "list_insights", err)
	}
	out := insightsOutput{Insights: make([]insight, len(view.Cards))}
	for i, c := range view.Cards {
		out.Insights[i] = insight{
			Key: c.Key, Rule: c.Rule, Headline: c.Headline, Evidence: c.Evidence,
			ActionLabel: c.Action.Label, ActionHref: c.Action.Href,
		}
	}
	return nil, out, nil
}
