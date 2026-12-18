package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openai/openai-go"
)

const maxOutfitNameLen = 40

type OutfitName struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

const nameOutfitPrompt = `Name this outfit.

ITEMS:
%s
Return ONLY JSON matching this schema:
%s

Rules:
- name: 2 to 5 words, at most 40 characters, title case
- description: one sentence, at most 120 characters, about the vibe or when to wear it
- no emoji, no quotes, no brand names, no markdown`

func (c *AIClient) NameOutfit(ctx context.Context, items []ItemSummary) (OutfitName, error) {
	var list strings.Builder
	for _, item := range items {
		fmt.Fprintf(&list, "- %s (%s, %s)\n", item.Name, item.Category, item.Color)
	}

	params := openai.ChatCompletionNewParams{
		Model:          c.textModel,
		ResponseFormat: jsonObjectResponseFormat(),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemOutfitNamer),
			openai.UserMessage(fmt.Sprintf(nameOutfitPrompt, list.String(), schemaString(OutfitName{}))),
		},
	}

	name, err := retryOnce(func() (OutfitName, error) {
		resp, err := c.completeChat(ctx, params)
		if err != nil {
			return OutfitName{}, fmt.Errorf("failed to ai chat: %w", err)
		}
		if len(resp.Choices) == 0 {
			return OutfitName{}, fmt.Errorf("failed to name outfit: %w", ErrUnparsableResponse)
		}

		text := resp.Choices[0].Message.Content
		name, err := parseOutfitName(text)
		if err != nil {
			c.logRejectedReply(ctx, modelReply{model: params.Model, text: text})
			return OutfitName{}, fmt.Errorf("failed to name outfit: %w", err)
		}
		return name, nil
	})
	return name, err
}

func parseOutfitName(response string) (OutfitName, error) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return OutfitName{}, ErrUnparsableResponse
	}

	var raw struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return OutfitName{}, fmt.Errorf("%w: %w", ErrUnparsableResponse, err)
	}

	name := truncateWords(tidy(raw.Name), maxOutfitNameLen)
	if name == "" {
		return OutfitName{}, ErrUnparsableResponse
	}
	return OutfitName{Name: name, Description: tidy(raw.Description)}, nil
}

func tidy(s string) string {
	return strings.Trim(strings.Join(strings.Fields(s), " "), `"'`)
}

func truncateWords(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := s[:limit+1]
	if i := strings.LastIndex(cut, " "); i > 0 {
		return cut[:i]
	}
	return s[:limit]
}
