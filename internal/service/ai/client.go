package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

type AIClient struct {
	client      openai.Client
	visionModel string
	textModel   string
	logger      *slog.Logger
}

func NewAIClient(baseURL, visionModel, textModel string, logger *slog.Logger) *AIClient {
	opts := []option.RequestOption{
		option.WithBaseURL(strings.TrimRight(baseURL, "/") + "/v1"),
		option.WithAPIKey("unused"),
	}

	return &AIClient{
		client:      openai.NewClient(opts...),
		visionModel: visionModel,
		textModel:   textModel,
		logger:      logger,
	}
}

type ItemSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Color    string `json:"color"`
	Brand    string `json:"brand"`
	ImageURL string `json:"image_url"`
	OutdoorLayer bool `json:"outdoor_layer,omitempty"`
}

type StyleMatchResult struct {
	MatchingItems []MatchedItem `json:"matching_items"`
}

type MatchedItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Score  int    `json:"score"`
}

type OutfitSuggestion struct {
	Items       []SuggestedItem `json:"items"`
	Reasoning   string          `json:"reasoning"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
}

type SuggestedItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	ImageURL string `json:"image_url"`
	Reason   string `json:"reason"`
}

type OutfitRating struct {
	Score        int      `json:"score"`
	Feedback     string   `json:"feedback"`
	Strengths    []string `json:"strengths"`
	Improvements []string `json:"improvements"`
}

type AnalyzeResult struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Color       string   `json:"color"`
	Brand       string   `json:"brand"`
	Tags        []string `json:"tags"`
}

const analyzeImagePrompt = `Look at this clothing item. Tell me:

1. What type is it? (Tops, Bottoms, Outerwear, Shoes, or Accessories)
2. What color is it?
3. Read any text on labels or tags - what brand name do you see?
4. Give a SHORT name (2-5 words, e.g. "Blue Denim Jeans", "White Cotton T-Shirt")
5. Give a DETAILED description (1-3 sentences covering fit, material, style, notable features)
6. List 3-5 style tags

Respond ONLY with JSON:
{"name": "Beige Cable-Knit Sweater", "description": "A warm cable-knit sweater...", "category": "Tops", "color": "Beige", "brand": "MR MARVIS", "tags": ["casual", "knitwear", "warm"]}

If no brand text visible, use "brand": ""`

func (c *AIClient) AnalyzeImage(ctx context.Context, imageBase64 string) (AnalyzeResult, error) {
	imageBase64 = stripDataURIPrefix(imageBase64)
	dataURL := "data:image/jpeg;base64," + imageBase64

	params := openai.ChatCompletionNewParams{
		Model: c.visionModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful fashion consultant and wardrobe assistant."),
			openai.UserMessage([]openai.ChatCompletionContentPartUnionParam{
				openai.TextContentPart(analyzeImagePrompt),
				openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
					URL: dataURL,
				}),
			}),
		},
	}

	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("failed to ai chat: %w", err)
	}

	responseText := resp.Choices[0].Message.Content
	c.logger.DebugContext(ctx, "ai raw response", "model", c.visionModel, "response", responseText)

	result := parseAnalyzeResult(responseText)
	c.logger.DebugContext(ctx, "ai parsed result", "name", result.Name, "category", result.Category, "color", result.Color, "brand", result.Brand, "tags", result.Tags)

	return result, nil
}

func (c *AIClient) FindStyleMatches(ctx context.Context, baseItem ItemSummary, allItems []ItemSummary, maxItems int) (StyleMatchResult, error) {
	var candidates strings.Builder
	for _, item := range allItems {
		fmt.Fprintf(&candidates, "- ID %s: %s (%s, %s)\n", item.ID, item.Name, item.Category, item.Color)
	}

	prompt := fmt.Sprintf(`I have this clothing item:
%s (%s, %s)

Find the top %d items from this wardrobe that would match well:
%s
Consider color coordination, style compatibility, formality level, and seasonal appropriateness.

For each matching item, give a score (0-100) and explain why it matches.

Respond ONLY with JSON:
{"matching_items": [{"id": "...", "name": "...", "reason": "...", "score": 85}]}`, baseItem.Name, baseItem.Category, baseItem.Color, maxItems, candidates.String())

	params := openai.ChatCompletionNewParams{
		Model: c.textModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful fashion consultant and wardrobe assistant."),
			openai.UserMessage(prompt),
		},
	}

	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return StyleMatchResult{}, fmt.Errorf("failed to ai chat: %w", err)
	}

	responseText := resp.Choices[0].Message.Content
	c.logger.DebugContext(ctx, "ai style match raw response", "model", c.textModel, "response", responseText)

	result := parseStyleMatchResult(responseText)
	c.logger.DebugContext(ctx, "ai style match parsed", "count", len(result.MatchingItems))

	return result, nil
}

type SuggestOutfitInput struct {
	Tags    []string
	Items   []ItemSummary
	Weather string
}

func suggestFor(tags []string) string {
	if len(tags) == 0 {
		return "casual"
	}
	return strings.Join(tags, ", ")
}

func (c *AIClient) SuggestOutfit(ctx context.Context, input SuggestOutfitInput) (OutfitSuggestion, error) {
	var itemList strings.Builder
	for _, item := range input.Items {
		marker := ""
		if item.OutdoorLayer {
			marker = " [outdoor layer]"
		}
		fmt.Fprintf(&itemList, "- ID %s: %s (%s, %s, image: %s)%s\n", item.ID, item.Name, item.Category, item.Color, item.ImageURL, marker)
	}

	weather := ""
	if input.Weather != "" {
		weather = fmt.Sprintf("\nTODAY'S WEATHER: %s\nDress for it (layers, waterproofs, breathable fabrics as needed).\n", input.Weather)
	}

	prompt := fmt.Sprintf(`Suggest a complete outfit for "%s" from the wardrobe below.
%s
AVAILABLE WARDROBE:
%s

RULES:
- Pick 3-5 items total
- MUST include at least one Top, one Bottom, one pair of Shoes
- Items marked [outdoor layer] are optional; include one only if the weather is cold or wet
- The 3-5 item count excludes outdoor layers
- Copy id, name, category EXACTLY from the list above
- Every item needs: id, name, category, reason (one sentence)
- Category must be exactly "Tops" or "Bottoms" or "Shoes" etc — no extra words

Output ONE line starting with JSON: followed by ONE object like this:
JSON:{"items":[{"id":"actual-id","name":"actual name","category":"Tops","reason":"why it fits"}],"reasoning":"one sentence","name":"outfit name","description":"one sentence"}

Nothing else after the JSON object.`, suggestFor(input.Tags), weather, itemList.String())

	params := openai.ChatCompletionNewParams{
		Model: c.textModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful fashion consultant and wardrobe assistant."),
			openai.UserMessage(prompt),
		},
	}

	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return OutfitSuggestion{}, fmt.Errorf("failed to ai chat: %w", err)
	}

	responseText := resp.Choices[0].Message.Content
	c.logger.DebugContext(ctx, "ai outfit suggestion raw response", "model", c.textModel, "response", responseText)

	result := parseOutfitSuggestion(responseText)
	c.logger.DebugContext(ctx, "ai outfit suggestion parsed", "count", len(result.Items))

	return result, nil
}

func (c *AIClient) RateOutfit(ctx context.Context, items []ItemSummary) (OutfitRating, error) {
	var itemList strings.Builder
	for _, item := range items {
		fmt.Fprintf(&itemList, "- %s (%s, %s)\n", item.Name, item.Category, item.Color)
	}

	prompt := fmt.Sprintf(`Rate this outfit combination on a scale of 0-10:

ITEMS:
%s

Consider:
- Color coordination and harmony
- Style consistency (formal/casual mix)
- Seasonal appropriateness
- Overall aesthetic balance

Respond ONLY with JSON:
{"score": 8, "feedback": "A well-balanced casual outfit with good color coordination.", "strengths": ["Great color palette", "Versatile pieces"], "improvements": ["Consider adding a layering piece", "Try a contrasting accessory"]}

Provide 2-3 strengths and 2-3 improvements. Score should be 0-10.`, itemList.String())

	params := openai.ChatCompletionNewParams{
		Model: c.textModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful fashion consultant and wardrobe assistant. Provide honest, constructive outfit ratings."),
			openai.UserMessage(prompt),
		},
	}

	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return OutfitRating{}, fmt.Errorf("failed to ai chat: %w", err)
	}

	responseText := resp.Choices[0].Message.Content
	c.logger.DebugContext(ctx, "ai outfit rating raw response", "model", c.textModel, "response", responseText)

	result := parseOutfitRating(responseText)
	c.logger.DebugContext(ctx, "ai outfit rating parsed", "score", result.Score)

	return result, nil
}

func (c *AIClient) IsAvailable(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := c.client.Models.List(ctx)
	return err == nil
}

func stripDataURIPrefix(s string) string {
	if idx := strings.Index(s, ","); idx != -1 && strings.HasPrefix(s, "data:") {
		return s[idx+1:]
	}
	return s
}

type WardrobeItem struct {
	Name     string
	Category string
	Color    string
	Brand    string
	Wears    int
}

type WardrobeAnalysis struct {
	Summary      string   `json:"summary"`
	MissingItems []string `json:"missing_items"`
	Strengths    []string `json:"strengths"`
	Tips         []string `json:"tips"`
}

var ErrUnparsableResponse = errors.New("unparsable ai response")

func (c *AIClient) AnalyzeWardrobe(ctx context.Context, items []WardrobeItem) (WardrobeAnalysis, error) {
	var itemList strings.Builder
	for _, item := range items {
		fmt.Fprintf(&itemList, "- %s (category: %s, colour: %s, brand: %s, worn %d times)\n", item.Name, item.Category, item.Color, item.Brand, item.Wears)
	}

	prompt := fmt.Sprintf(`Analyse this wardrobe of %d items.

WARDROBE:
%s
Answer three questions:
- What gaps exist (missing pieces that would unlock more outfits)?
- What strengths does it already have?
- What concrete next steps would make it more versatile?

If the wardrobe is small, say in the summary that advice is based on limited coverage.

Respond ONLY with JSON:
{"summary": "Two or three sentences.", "missing_items": ["A neutral knit jumper"], "strengths": ["Strong denim basics"], "tips": ["Wear the blazer with jeans for smart-casual days"]}

Give 2-4 entries for each list. Keep every entry to one short sentence.`, len(items), itemList.String())

	params := openai.ChatCompletionNewParams{
		Model: c.textModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful fashion consultant and wardrobe assistant. Give honest, practical wardrobe advice."),
			openai.UserMessage(prompt),
		},
	}

	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return WardrobeAnalysis{}, fmt.Errorf("failed to ai chat: %w", err)
	}
	if len(resp.Choices) == 0 {
		return WardrobeAnalysis{}, fmt.Errorf("failed to analyse wardrobe: %w", ErrUnparsableResponse)
	}

	responseText := resp.Choices[0].Message.Content
	c.logger.DebugContext(ctx, "ai wardrobe analysis raw response", "model", c.textModel, "response", responseText)

	result, ok := parseWardrobeAnalysis(responseText)
	if !ok {
		return WardrobeAnalysis{}, fmt.Errorf("failed to analyse wardrobe: %w", ErrUnparsableResponse)
	}
	return result, nil
}

type ProductExtract struct {
	Name        string `json:"name"`
	Brand       string `json:"brand"`
	Category    string `json:"category"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Materials   []ProductMaterial `json:"materials"`
}

type ProductMaterial struct {
	Name    string `json:"name"`
	Percent *int   `json:"percent,omitempty"`
}

const extractProductPrompt = `Extract the clothing product details from the page summary below.

PAGE SUMMARY:
%s

Return ONLY JSON with these fields (use "" when you can't infer a value):
{"name": "short product name", "brand": "brand name", "category": "one of Tops, Bottoms, Shoes, Outerwear, Accessories, Dresses", "color": "short colour", "description": "1-2 sentences", "materials": [{"name": "Polyester", "percent": 70}, {"name": "Elastane", "percent": 30}]}

Rules:
- category must be exactly one of: Tops, Bottoms, Shoes, Outerwear, Accessories, Dresses
- keep color short (a few words)
- materials: one entry per fibre or material in the composition, with its percentage when the page gives one (omit "percent" otherwise); use [] when unknown
- only fill fields you can infer; use "" otherwise`

func (c *AIClient) ExtractProduct(ctx context.Context, pageText string) (ProductExtract, error) {
	prompt := fmt.Sprintf(extractProductPrompt, pageText)

	params := openai.ChatCompletionNewParams{
		Model: c.textModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful fashion catalogue assistant."),
			openai.UserMessage(prompt),
		},
	}

	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return ProductExtract{}, fmt.Errorf("failed to ai chat: %w", err)
	}
	if len(resp.Choices) == 0 {
		return ProductExtract{}, fmt.Errorf("failed to extract product: %w", ErrUnparsableResponse)
	}

	responseText := resp.Choices[0].Message.Content
	c.logger.DebugContext(ctx, "ai product extract raw response", "model", c.textModel, "response", responseText)

	return parseProductExtract(responseText), nil
}

type CareItem struct {
	Name      string
	Category  string
	Materials []string
}

const suggestCarePrompt = `Give short care advice for this clothing item.

Name: %s
Category: %s
Materials: %s

Return ONLY JSON: {"tips": ["tip", "tip"]}

Rules:
- 2 to 4 tips, each under 90 characters
- cover washing or cleaning, drying, and weather or storage when relevant
- base the advice on the item type and every material listed
- no brand names, no markdown`

func (c *AIClient) SuggestCare(ctx context.Context, item CareItem) ([]string, error) {
	materials := strings.Join(item.Materials, ", ")
	if materials == "" {
		materials = "unknown"
	}
	prompt := fmt.Sprintf(suggestCarePrompt, item.Name, item.Category, materials)

	resp, err := c.client.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model: c.textModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful garment care assistant."),
			openai.UserMessage(prompt),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to ai chat: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("failed to suggest care: %w", ErrUnparsableResponse)
	}

	tips, err := parseCareTips(resp.Choices[0].Message.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to suggest care: %w", err)
	}
	return tips, nil
}
