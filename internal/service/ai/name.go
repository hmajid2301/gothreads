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

type NameOutfitInput struct {
	Items  []ItemSummary
	Photos []RatingPhoto
}

func (c *AIClient) NameOutfit(ctx context.Context, in NameOutfitInput) (OutfitName, error) {
	var list strings.Builder
	for _, item := range in.Items {
		fmt.Fprintf(&list, "- %s (%s, %s)\n", item.Name, item.Category, item.Color)
	}

	prompt := fmt.Sprintf(nameOutfitPrompt, list.String(), schemaString(OutfitName{}))
	if len(in.Photos) > 0 {
		text, err := c.completeVision(ctx, visionInput{System: systemOutfitNamer, Prompt: fmt.Sprintf("%s\nUse the attached look or garment covers as visual evidence.", prompt), Photos: in.Photos})
		if err != nil {
			return OutfitName{}, err
		}
		result, err := parseOutfitName(text)
		if err != nil {
			return OutfitName{}, ErrUnparsableResponse
		}
		return result, nil
	}

	params := openai.ChatCompletionNewParams{
		Model:          c.textModel,
		ResponseFormat: jsonObjectResponseFormat(),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemOutfitNamer),
			openai.UserMessage(prompt),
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
