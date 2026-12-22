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

type OutfitNameItem struct {
	Name          string
	Category      string
	Color         string
	Brand         string
	Description   string
	Materials     string
	Seasons       []string
	AccessoryType string
	OuterwearType string
	OutdoorLayer  bool
}

type NameOutfitInput struct {
	Items   []OutfitNameItem
	Photos  []RatingPhoto
	Current string
}

const nameOutfitTemperature = 1.0

const nameOutfitPrompt = `Give this outfit a distinctive name that is memorable and only fits this outfit, so it stands out in a list of saved outfits.

ITEMS:
%s
Return ONLY JSON matching this schema:
%s

How to build the name:
- Work out the dress level (relaxed, smart casual, smart, formal) and the weather from the categories, materials, seasons and outdoor layers
- Pick one concrete, everyday plan that fits both, like a real entry in a diary
- Usually pair that plan with one standout piece or texture in plain words, so the name says what to wear and when (e.g. Wool Overshirt, Camel Overcoat, Suede Sneakers, Linen Shirt)
- Skip the obvious first idea for this kind of outfit and choose a fresher, more specific plan
- Style examples only, never reuse them: Overcoat for the Opera, Linen Shirt Ferry Ride, Suede Sneakers Vinyl Hunt, Merino and a Job Interview

Rules:
- name: 2 to 5 words, at most 40 characters, title case, plain words, no puns
- name: never brands or product line names (the word before a * in an item name is a product line)
- name: avoid vague words that fit any outfit: Look, Outfit, Vibes, Style, Stroll, Getaway, Vacation, Adventure, Outing, Casual, Chic, Urban, City, Essentials, Layers
- description: one sentence, at most 120 characters, about the plan and the weather, not a list of the items
- no emoji, no quotes, no markdown`

const nameOutfitRetryPrompt = `

The outfit is currently called %q. Pick a different kind of plan, not a variation of that name or its setting.`

func (c *AIClient) NameOutfit(ctx context.Context, in NameOutfitInput) (OutfitName, error) {
	var list strings.Builder
	for _, item := range in.Items {
		fmt.Fprintf(&list, "- %s\n", outfitNameItemLine(item))
	}
	prompt := fmt.Sprintf(nameOutfitPrompt, list.String(), schemaString(OutfitName{}))
	if current := truncateRunes(tidy(in.Current), maxOutfitNameLen); current != "" {
		prompt += fmt.Sprintf(nameOutfitRetryPrompt, current)
	}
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
		Temperature:    openai.Float(nameOutfitTemperature),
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

func outfitNameItemLine(item OutfitNameItem) string {
	fields := []string{item.Name}
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			fields = append(fields, fmt.Sprintf("%s: %s", label, value))
		}
	}
	add("category", item.Category)
	add("type", item.AccessoryType)
	add("type", item.OuterwearType)
	add("colour", item.Color)
	add("brand", item.Brand)
	add("materials", item.Materials)
	add("seasons", strings.Join(item.Seasons, ", "))
	if item.OutdoorLayer {
		fields = append(fields, "outdoor layer")
	}
	add("description", truncateRunes(tidy(item.Description), maxItemDescriptionLen))
	return strings.Join(fields, " | ")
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
