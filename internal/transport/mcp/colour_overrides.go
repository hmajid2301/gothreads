package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/outfitformula"
)

type colourOverride struct {
	A       string `json:"a"`
	B       string `json:"b"`
	Verdict string `json:"verdict"`
	Default string `json:"default"`
}

type colourOverridesOutput struct {
	Overrides []colourOverride `json:"overrides"`
}

type colourOverrideOutput struct {
	Override colourOverride `json:"override"`
}

type colourPairInput struct {
	A string `json:"a" jsonschema:"first swatch: Beige, Black, Blue, Brown, Burgundy, Green, Grey, Light blue, Navy, Orange, Pattern, Pink, Purple, Red, Stripes, White or Yellow"`
	B string `json:"b" jsonschema:"second swatch, same values; may equal a"`
}

type setColourOverrideInput struct {
	colourPairInput
	Verdict string `json:"verdict" jsonschema:"clash or fine"`
}

type removeColourOverrideOutput struct {
	Removed bool `json:"removed"`
}

func (t *tools) registerColourOverrides(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	if t.colours == nil {
		return
	}
	const effect = "Overrides change which top–bottom colour pairs count as clashes in outfit counts and gaps (collections and gaps); only the top–bottom pair is checked, never shoes."
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_colour_overrides", Annotations: readOnly,
		Description: fmt.Sprintf("List the user's colour pair overrides with the built-in level (good, ok or clash) each one replaces. %s", effect),
	}, t.listColourOverrides)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_colour_override", Annotations: write("Set colour override", true),
		Description: fmt.Sprintf("Mark a swatch pair as fine or as a clash, replacing the built-in rule. Pairs are unordered; setting an existing pair updates it. "+
			"Two patterns (Pattern or Stripes) can't be overridden. %s Requires write access.", effect),
	}, t.setColourOverride)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "remove_colour_override", Annotations: write("Remove colour override", true),
		Description: fmt.Sprintf("Remove a colour pair override so the built-in rule applies again. Removing a pair with no override does nothing. %s Requires write access.", effect),
	}, t.removeColourOverride)
}

func (t *tools) listColourOverrides(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, colourOverridesOutput, error) {
	overrides, err := t.colours.List(ctx)
	if err != nil {
		return nil, colourOverridesOutput{}, t.toolError(ctx, "list_colour_overrides", err)
	}
	out := colourOverridesOutput{Overrides: make([]colourOverride, len(overrides))}
	for i, o := range overrides {
		out.Overrides[i] = toColourOverride(o)
	}
	return nil, out, nil
}

func (t *tools) setColourOverride(ctx context.Context, _ *mcp.CallToolRequest, in setColourOverrideInput) (*mcp.CallToolResult, colourOverrideOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, colourOverrideOutput{}, err
	}
	a, b, err := colourPair(in.colourPairInput)
	if err != nil {
		return nil, colourOverrideOutput{}, err
	}
	verdict := strings.ToLower(strings.TrimSpace(in.Verdict))
	if verdict != outfitformula.VerdictClash && verdict != outfitformula.VerdictFine {
		return nil, colourOverrideOutput{}, fmt.Errorf("%w: verdict must be clash or fine", errInvalidInput)
	}
	user := identity.MustGetFromContext(ctx)
	saved, err := t.colours.Set(ctx, service.SetColourOverrideInput{UserID: user.UserID, A: a, B: b, Verdict: verdict})
	if err != nil {
		return nil, colourOverrideOutput{}, t.toolError(ctx, "set_colour_override", err)
	}
	return nil, colourOverrideOutput{Override: toColourOverride(saved)}, nil
}

func (t *tools) removeColourOverride(ctx context.Context, _ *mcp.CallToolRequest, in colourPairInput) (*mcp.CallToolResult, removeColourOverrideOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, removeColourOverrideOutput{}, err
	}
	a, b, err := colourPair(in)
	if err != nil {
		return nil, removeColourOverrideOutput{}, err
	}
	if err := t.colours.Remove(ctx, a, b); err != nil {
		return nil, removeColourOverrideOutput{}, t.toolError(ctx, "remove_colour_override", err)
	}
	return nil, removeColourOverrideOutput{Removed: true}, nil
}

func colourPair(in colourPairInput) (string, string, error) {
	a, err := requiredSwatch(in.A)
	if err != nil {
		return "", "", err
	}
	b, err := requiredSwatch(in.B)
	if err != nil {
		return "", "", err
	}
	if outfitformula.IsPattern(a) && outfitformula.IsPattern(b) {
		return "", "", fmt.Errorf("%w: two patterns (%s + %s) can't be overridden; the pattern rule handles them", errInvalidInput, a, b)
	}
	return a, b, nil
}

func requiredSwatch(raw string) (string, error) {
	s, err := optionalSwatch(raw)
	if err != nil || s == "" {
		return "", fmt.Errorf("%w: unknown swatch %q; use one of: %s", errInvalidInput, raw, strings.Join(colours.Swatches, ", "))
	}
	return s, nil
}

func toColourOverride(o service.ColourOverride) colourOverride {
	return colourOverride{A: o.A, B: o.B, Verdict: o.Verdict, Default: o.Default.String()}
}
