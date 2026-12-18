package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/openai/openai-go"
)

type FitRuleInput struct {
	Name string
	Rule string
}

type FitPhotoInput struct {
	Pose        string
	Base64      string
	ContentType string
}

type CheckFitInput struct {
	Category string
	ItemName string
	Size     string
	Rules    []FitRuleInput
	Guides   []string
	Photos   []FitPhotoInput
}

type FitFindingResult struct {
	Rule      string   `json:"rule"`
	Status    string   `json:"status" jsonschema:"enum=ok,enum=watch,enum=issue"`
	Direction string   `json:"direction,omitempty" jsonschema:"enum=tight,enum=loose,enum=short,enum=long"`
	Note      string   `json:"note"`
	Pose      string   `json:"pose"`
	X         *float64 `json:"x,omitempty"`
	Y         *float64 `json:"y,omitempty"`
}

type CheckFitResult struct {
	Level    int                `json:"level" jsonschema:"minimum=1,maximum=5"`
	Verdict  string             `json:"verdict"`
	Tip      string             `json:"tip"`
	Findings []FitFindingResult `json:"findings"`
}

const checkFitPrompt = `Judge how this %s fits the person wearing it, from the photos below. Judge only the fit on their body, not the style, colour or quality of the garment.

ITEM: %s
SIZE: %s

PHOTOS (in order):
%s
FIT RULES (give exactly one finding per rule):
%s
GUIDES THE USER TRUSTS:
%s

Return ONLY JSON matching this schema:
%s

Rules:
- level is one number: 1 Doesn't fit, 2 Fits badly, 3 Wearable, 4 Fits well, 5 Fits perfectly
- each finding names one rule exactly as written and the pose of the photo that shows it best
- status is ok, watch or issue; direction (tight, loose, short or long) only for watch or issue
- note is one short sentence about what you see
- x and y (0 to 1, from the top-left) mark the spot on that photo; leave them out if unsure
- verdict is under 60 characters, tip under 160 characters with one practical fix
- no markdown`

const (
	maxFitVerdict = 60
	maxFitTip     = 160
	maxFitRules   = 5
	maxRuleName   = 32
	maxRuleText   = 160
)

func (c *AIClient) CheckFit(ctx context.Context, in CheckFitInput) (CheckFitResult, error) {
	var photos, rules, guides strings.Builder
	poses := make([]string, len(in.Photos))
	for i, p := range in.Photos {
		poses[i] = p.Pose
		fmt.Fprintf(&photos, "Photo %d: %s\n", i+1, p.Pose)
	}
	for _, r := range in.Rules {
		fmt.Fprintf(&rules, "- %s: %s\n", r.Name, r.Rule)
	}
	for _, g := range in.Guides {
		fmt.Fprintf(&guides, "- %s\n", g)
	}
	if len(in.Guides) == 0 {
		guides.WriteString("None.\n")
	}

	parts := []openai.ChatCompletionContentPartUnionParam{
		openai.TextContentPart(fmt.Sprintf(checkFitPrompt, in.Category, in.ItemName, in.Size, photos.String(), rules.String(), guides.String(), schemaString(CheckFitResult{}))),
	}
	for _, p := range in.Photos {
		parts = append(parts, openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
			URL: fmt.Sprintf("data:%s;base64,%s", p.ContentType, p.Base64),
		}))
	}
	params := openai.ChatCompletionNewParams{
		Model:          c.visionModel,
		ResponseFormat: jsonObjectResponseFormat(),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemHonestWardrobeAdvice),
			openai.UserMessage(parts),
		},
	}

	return retryOnce(func() (CheckFitResult, error) {
		text, err := c.completeJSON(ctx, params)
		if err != nil {
			return CheckFitResult{}, fmt.Errorf("failed to check fit: %w", err)
		}
		var raw CheckFitResult
		jsonStr, _ := extractJSONObject(text)
		if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
			c.logRejectedReply(ctx, modelReply{model: params.Model, text: text})
			return CheckFitResult{}, fmt.Errorf("failed to check fit: %w", ErrUnparsableResponse)
		}
		res, err := sanitizeCheckFit(raw, in.Rules, poses)
		if err != nil {
			c.logRejectedReply(ctx, modelReply{model: params.Model, text: text})
			return CheckFitResult{}, fmt.Errorf("failed to check fit: %w", err)
		}
		return res, nil
	})
}

func sanitizeCheckFit(r CheckFitResult, rules []FitRuleInput, poses []string) (CheckFitResult, error) {
	if r.Level < 1 {
		return CheckFitResult{}, ErrUnparsableResponse
	}
	out := CheckFitResult{
		Level:    min(r.Level, 5),
		Verdict:  truncateRunes(strings.TrimSpace(r.Verdict), maxFitVerdict),
		Tip:      truncateRunes(strings.TrimSpace(r.Tip), maxFitTip),
		Findings: []FitFindingResult{},
	}
	for _, f := range r.Findings {
		ruleIdx := slices.IndexFunc(rules, func(x FitRuleInput) bool { return strings.EqualFold(x.Name, strings.TrimSpace(f.Rule)) })
		if ruleIdx < 0 || !slices.Contains(poses, f.Pose) {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(f.Status))
		if status != "ok" && status != "watch" && status != "issue" {
			continue
		}
		dir := strings.ToLower(strings.TrimSpace(f.Direction))
		if status == "ok" || !slices.Contains([]string{"tight", "loose", "short", "long"}, dir) {
			dir = ""
		}
		out.Findings = append(out.Findings, FitFindingResult{
			Rule:      rules[ruleIdx].Name,
			Status:    status,
			Direction: dir,
			Note:      strings.TrimSpace(f.Note),
			Pose:      f.Pose,
			X:         unitOrNil(f.X),
			Y:         unitOrNil(f.Y),
		})
	}
	return out, nil
}

func unitOrNil(v *float64) *float64 {
	if v == nil || *v < 0 || *v > 1 {
		return nil
	}
	return v
}

type SuggestFitRulesInput struct {
	Category    string
	Existing    []FitRuleInput
	Text        string
	ImageBase64 string
	ContentType string
}

type FitRuleSuggestion struct {
	Name string `json:"name"`
	Rule string `json:"rule"`
}

type fitRuleSuggestions struct {
	Rules []FitRuleSuggestion `json:"rules"`
}

const suggestFitRulesPrompt = `Suggest up to 5 short fit rules for %s, taken from the source below. A fit rule says how the garment should sit on the body (for example "Shoulders: Seam sits on the shoulder bone").

RULES THE USER ALREADY HAS:
%s
SOURCE:
%s

Return ONLY JSON matching this schema:
%s

Rules:
- name under 32 characters, rule under 160 characters
- only rules the source supports; skip ones the user already has
- no markdown`

func (c *AIClient) SuggestFitRules(ctx context.Context, in SuggestFitRulesInput) ([]FitRuleSuggestion, error) {
	var existing strings.Builder
	for _, r := range in.Existing {
		fmt.Fprintf(&existing, "- %s: %s\n", r.Name, r.Rule)
	}
	source := in.Text
	model := c.textModel
	if in.ImageBase64 != "" {
		source = "The attached reference photo."
		model = c.visionModel
	}
	prompt := fmt.Sprintf(suggestFitRulesPrompt, in.Category, existing.String(), source, schemaString(fitRuleSuggestions{}))

	user := openai.UserMessage(prompt)
	if in.ImageBase64 != "" {
		user = openai.UserMessage([]openai.ChatCompletionContentPartUnionParam{
			openai.TextContentPart(prompt),
			openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{URL: fmt.Sprintf("data:%s;base64,%s", in.ContentType, in.ImageBase64)}),
		})
	}
	params := openai.ChatCompletionNewParams{
		Model:          model,
		ResponseFormat: jsonObjectResponseFormat(),
		Messages:       []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(systemHonestWardrobeAdvice), user},
	}

	text, err := c.completeJSON(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to suggest fit rules: %w", err)
	}
	var raw fitRuleSuggestions
	jsonStr, _ := extractJSONObject(text)
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		c.logRejectedReply(ctx, modelReply{model: params.Model, text: text})
		return nil, fmt.Errorf("failed to suggest fit rules: %w", ErrUnparsableResponse)
	}

	out := []FitRuleSuggestion{}
	for _, s := range raw.Rules {
		name, rule := strings.TrimSpace(s.Name), strings.TrimSpace(s.Rule)
		if n := utf8.RuneCountInString(name); n == 0 || n > maxRuleName {
			continue
		}
		if n := utf8.RuneCountInString(rule); n == 0 || n > maxRuleText {
			continue
		}
		dup := slices.ContainsFunc(in.Existing, func(e FitRuleInput) bool { return strings.EqualFold(e.Name, name) }) ||
			slices.ContainsFunc(out, func(e FitRuleSuggestion) bool { return strings.EqualFold(e.Name, name) })
		if dup {
			continue
		}
		out = append(out, FitRuleSuggestion{Name: name, Rule: rule})
		if len(out) == maxFitRules {
			break
		}
	}
	return out, nil
}
