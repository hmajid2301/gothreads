package ai

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/carelabel"
)

func TestParseAnalyzeResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  AnalyzeResult
	}{
		{
			name:  "valid json",
			input: `{"name": "Blue Shirt", "description": "A nice shirt", "category": "Tops", "color": "Blue", "brand": "Uniqlo", "tags": ["casual", "cotton"]}`,
			want: AnalyzeResult{
				Name:        "Blue Shirt",
				Description: "A nice shirt",
				Category:    "Tops",
				Color:       "Blue",
				Brand:       "Uniqlo",
				Tags:        []string{"casual", "cotton"},
			},
		},
		{
			name:  "photo label keeps partial composition and care wording",
			input: `{"name":"Jacket","materials":[{"name":"Wool","part":"Shell","percent":80},{"name":"Cotton","part":"Lining"}],"care_instructions":[{"kind":"gentle_wash","text":"Gentle wash at max 30°C","max_temp_c":30},{"kind":"iron","text":"Iron","heat":"high"}]}`,
			want:  AnalyzeResult{Name: "Jacket", Tags: []string{}, Materials: []ProductMaterial{{Name: "Wool", Part: "Shell", Percent: intPtr(80)}, {Name: "Cotton", Part: "Lining"}}, CareInstructions: []carelabel.Instruction{{Kind: carelabel.GentleWash, Text: "Gentle wash at max 30°C", MaxTempC: intPtr(30)}, {Kind: carelabel.Iron, Text: "Iron"}}},
		},
		{
			name:  "malformed optional label data preserves visible details",
			input: `{"name":"Jacket","materials":"illegible","care_instructions":false}`,
			want:  AnalyzeResult{Name: "Jacket", Tags: []string{}},
		},
		{
			name:  "json in code fence",
			input: "```json\n{\"name\": \"Jeans\", \"category\": \"Bottoms\", \"color\": \"Denim\", \"tags\": []}\n```",
			want: AnalyzeResult{
				Name:     "Jeans",
				Category: "Bottoms",
				Color:    "Denim",
				Tags:     []string{},
			},
		},
		{
			name:  "json with surrounding text",
			input: "Here is the result:\n{\"name\": \"Sneakers\", \"category\": \"Shoes\", \"color\": \"White\"}\nHope that helps!",
			want: AnalyzeResult{
				Name:     "Sneakers",
				Category: "Shoes",
				Color:    "White",
				Tags:     []string{},
			},
		},
		{
			name:  "color as array",
			input: `{"name": "Shirt", "category": "Tops", "color": ["navy", "blue"], "tags": ["formal"]}`,
			want: AnalyzeResult{
				Name:     "Shirt",
				Category: "Tops",
				Color:    "navy, blue",
				Tags:     []string{"formal"},
			},
		},
		{
			name:  "no json braces returns default",
			input: "I cannot analyze this image",
			want:  defaultAnalyzeResult(),
		},
		{
			name:  "invalid json returns default",
			input: "{not valid json}",
			want:  defaultAnalyzeResult(),
		},
		{
			name:  "empty string returns default",
			input: "",
			want:  defaultAnalyzeResult(),
		},
		{
			name:  "missing tags defaults to empty slice",
			input: `{"name": "Hat", "category": "Accessories", "color": "Black"}`,
			want: AnalyzeResult{
				Name:     "Hat",
				Category: "Accessories",
				Color:    "Black",
				Tags:     []string{},
			},
		},
		{
			name:  "keeps a listed swatch",
			input: `{"name": "Tee", "category": "Tops", "color": "Ecru", "color_swatch": "white"}`,
			want:  AnalyzeResult{Name: "Tee", Category: "Tops", Color: "Ecru", ColorSwatch: "White", Tags: []string{}},
		},
		{
			name:  "drops an unlisted swatch",
			input: `{"name": "Tee", "category": "Tops", "color": "Navy", "color_swatch": "Midnight"}`,
			want:  AnalyzeResult{Name: "Tee", Category: "Tops", Color: "Navy", Tags: []string{}},
		},
		{
			name:  "keeps a formality value",
			input: `{"name": "Chinos", "category": "Bottoms", "formality": "smart_casual"}`,
			want:  AnalyzeResult{Name: "Chinos", Category: "Bottoms", Formality: "smart_casual", Tags: []string{}},
		},
		{
			name:  "keeps a formality label",
			input: `{"name": "Blazer", "category": "Outerwear", "formality": "Smart"}`,
			want:  AnalyzeResult{Name: "Blazer", Category: "Outerwear", Formality: "smart", Tags: []string{}},
		},
		{
			name:  "drops an unknown formality",
			input: `{"name": "Robe", "category": "Tops", "formality": "loungey"}`,
			want:  AnalyzeResult{Name: "Robe", Category: "Tops", Tags: []string{}},
		},
		{
			name:  "keeps a pattern value",
			input: `{"name": "Tee", "category": "Tops", "pattern": "polka_dot"}`,
			want:  AnalyzeResult{Name: "Tee", Category: "Tops", Pattern: "polka_dot", Tags: []string{}},
		},
		{
			name:  "keeps a pattern label",
			input: `{"name": "Coat", "category": "Outerwear", "pattern": "Houndstooth"}`,
			want:  AnalyzeResult{Name: "Coat", Category: "Outerwear", Pattern: "houndstooth", Tags: []string{}},
		},
		{
			name:  "drops an unknown pattern",
			input: `{"name": "Tee", "category": "Tops", "pattern": "spotted"}`,
			want:  AnalyzeResult{Name: "Tee", Category: "Tops", Tags: []string{}},
		},
		{
			name:  "code fence with no json prefix",
			input: "```\n{\"name\": \"Coat\", \"category\": \"Outerwear\", \"color\": \"Grey\"}\n```",
			want: AnalyzeResult{
				Name:     "Coat",
				Category: "Outerwear",
				Color:    "Grey",
				Tags:     []string{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _ := parseAnalyzeResult(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestStripCodeFences(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain json", `{"a":1}`, `{"a":1}`},
		{"json code fence", "```json\n{\"a\":1}\n```", `{"a":1}`},
		{"plain code fence", "```\n{\"a\":1}\n```", `{"a":1}`},
		{"with whitespace", "  ```json\n{\"a\":1}\n```  ", `{"a":1}`},
		{"no fence", `{"a":1}`, `{"a":1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, stripCodeFences(tt.input))
		})
	}
}

func TestParseStyleMatchResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  StyleMatchResult
	}{
		{
			name:  "valid result",
			input: `{"matching_items": [{"id": "1", "name": "Shirt", "reason": "color match", "score": 85}]}`,
			want: StyleMatchResult{
				MatchingItems: []MatchedItem{
					{ID: "1", Name: "Shirt", Reason: "color match", Score: 85},
				},
			},
		},
		{
			name:  "empty items",
			input: `{"matching_items": []}`,
			want:  StyleMatchResult{MatchingItems: []MatchedItem{}},
		},
		{
			name:  "no json returns empty slice",
			input: "no json here",
			want:  StyleMatchResult{MatchingItems: []MatchedItem{}},
		},
		{
			name:  "null items returns empty slice",
			input: `{"matching_items": null}`,
			want:  StyleMatchResult{MatchingItems: []MatchedItem{}},
		},
		{
			name:  "code fenced",
			input: "```json\n{\"matching_items\": [{\"id\": \"2\", \"name\": \"Pants\", \"reason\": \"style\", \"score\": 70}]}\n```",
			want: StyleMatchResult{
				MatchingItems: []MatchedItem{
					{ID: "2", Name: "Pants", Reason: "style", Score: 70},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _ := parseStyleMatchResult(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestColor_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"string value", `"Blue"`, "Blue"},
		{"array value", `["Navy","Blue"]`, "Navy, Blue"},
		{"single array", `["Red"]`, "Red"},
		{"null value", `null`, ""},
		{"number value", `42`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var c color
			err := c.UnmarshalJSON([]byte(tt.input))
			assert.NoError(t, err)
			assert.Equal(t, tt.want, c.String())
		})
	}
}

func TestDefaultAnalyzeResult(t *testing.T) {
	t.Parallel()

	result := defaultAnalyzeResult()
	assert.Equal(t, "", result.Name)
	assert.Equal(t, "Unable to analyze", result.Description)
	assert.Equal(t, "Unknown", result.Category)
	assert.Equal(t, "Unknown", result.Color)
	assert.Equal(t, "", result.Brand)
	assert.Equal(t, []string{}, result.Tags)
}

func TestParseOutfitSuggestion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  OutfitSuggestion
	}{
		{
			name:  "valid json",
			input: `{"items": [{"id": "abc", "name": "Blue Shirt", "category": "Tops", "reason": "Versatile base piece"}], "reasoning": "Classic casual look"}`,
			want: OutfitSuggestion{
				Items:     []SuggestedItem{{ID: "abc", Name: "Blue Shirt", Category: "Tops", Reason: "Versatile base piece"}},
				Reasoning: "Classic casual look",
			},
		},
		{
			name:  "code fenced",
			input: "```json\n{\"items\": [{\"id\": \"1\", \"name\": \"Jeans\", \"category\": \"Bottoms\", \"reason\": \"goes with anything\"}], \"reasoning\": \"Simple\"}\n```",
			want: OutfitSuggestion{
				Items:     []SuggestedItem{{ID: "1", Name: "Jeans", Category: "Bottoms", Reason: "goes with anything"}},
				Reasoning: "Simple",
			},
		},
		{
			name:  "no items returns empty slice",
			input: `{"reasoning": "No items found"}`,
			want:  OutfitSuggestion{Items: []SuggestedItem{}, Reasoning: "No items found"},
		},
		{
			name:  "malformed returns empty",
			input: `not json at all`,
			want:  OutfitSuggestion{Items: []SuggestedItem{}},
		},
		{
			name:  "multiple items",
			input: `{"items": [{"id": "a", "name": "A", "category": "Tops", "reason": "r1"}, {"id": "b", "name": "B", "category": "Bottoms", "reason": "r2"}], "reasoning": "combo"}`,
			want: OutfitSuggestion{
				Items:     []SuggestedItem{{ID: "a", Name: "A", Category: "Tops", Reason: "r1"}, {ID: "b", Name: "B", Category: "Bottoms", Reason: "r2"}},
				Reasoning: "combo",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _ := parseOutfitSuggestion(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseOutfitSuggestion_NilItemsExplicit(t *testing.T) {
	t.Parallel()

	got, _ := parseOutfitSuggestion(`{"items": null, "reasoning": "nothing"}`)
	assert.NotNil(t, got.Items)
	assert.Empty(t, got.Items)
	assert.Equal(t, "nothing", got.Reasoning)
}

func TestParseOutfitSuggestion_EndBeforeStart(t *testing.T) {
	t.Parallel()

	got, _ := parseOutfitSuggestion(`}not json{`)
	assert.Empty(t, got.Items)
}

func TestParseOutfitSuggestion_NoClosingBrace(t *testing.T) {
	t.Parallel()

	got, _ := parseOutfitSuggestion(`{"items": []`)
	assert.Empty(t, got.Items)
}

func TestParseOutfitSuggestion_InvalidJsonBetweenBraces(t *testing.T) {
	t.Parallel()

	got, _ := parseOutfitSuggestion(`{not valid json}`)
	assert.Empty(t, got.Items)
}

func TestParseOutfitSuggestion_JSONSentinel(t *testing.T) {
	t.Parallel()

	input := `Here's my suggestion for your outfit.

The combination works because the colors complement each other.

JSON:{"items": [{"id": "abc-123", "name": "Blue Shirt", "category": "Tops", "reason": "Classic look"}, {"id": "def-456", "name": "Dark Jeans", "category": "Bottoms", "reason": "Versatile base"}], "reasoning": "Casual and clean", "name": "Weekend Vibes", "description": "Laid-back yet put together"}`

	got, _ := parseOutfitSuggestion(input)
	assert.Len(t, got.Items, 2)
	assert.Equal(t, "abc-123", got.Items[0].ID)
	assert.Equal(t, "Blue Shirt", got.Items[0].Name)
	assert.Equal(t, "def-456", got.Items[1].ID)
	assert.Equal(t, "Weekend Vibes", got.Name)
	assert.Equal(t, "Laid-back yet put together", got.Description)
}

func TestParseOutfitSuggestion_JSONSentinelWithTrailingText(t *testing.T) {
	t.Parallel()

	input := `JSON:{"items": [{"id": "x", "name": "Hat", "category": "Accessories", "reason": "Nice"}], "reasoning": "ok"}`

	got, _ := parseOutfitSuggestion(input)
	assert.Len(t, got.Items, 1)
	assert.Equal(t, "x", got.Items[0].ID)
}

func TestParseOutfitSuggestion_JSONSentinelWithTrailingGarbage(t *testing.T) {
	t.Parallel()

	input := `Some reasoning text here.

JSON:{"items":[{"id":"abc","name":"Shirt","category":"Tops","reason":"Nice"}],"reasoning":"combo","name":"Weekend","description":"Casual"}},{"item":"Casual Outfit","items":["<JSON Output Above>"}]}`

	got, _ := parseOutfitSuggestion(input)
	assert.Len(t, got.Items, 1)
	assert.Equal(t, "abc", got.Items[0].ID)
	assert.Equal(t, "Shirt", got.Items[0].Name)
	assert.Equal(t, "Weekend", got.Name)
}

func TestParseOutfitSuggestion_MalformedWithTemplateCopy(t *testing.T) {
	t.Parallel()

	input := `Here's the outfit JSON object:

JSON:{"items":[
    {"id": "7215004f-a671-4f64-a030-0f3f802d2277", "name": "Easies Navy", "category": "Bottoms", "reason": "Navy bottom"},
    {"id": "9da7ff79-0e11-4730-93aa-d0347b68ada0", "name": "Navy Button-Down Shirt", "category": "Tops", "reason": "Classic shirt"},
    {"id": "68f09188-7e65-4f3c-9359-e5f98cc047a6", "name": "Navy Adidas Gazelle Sneakers", "category": "Shoes", "reason": "Versatile sneakers"}
],
"items": [{"id": "10672a82-14c0-49ac-85cc-f84f172dfe52", "name": "Navy Knit Beanie", "category": "Accessories", (reason": "adds style"})],
"items": [{"id": "14ecc0b3-6cdc-4020-b6d9-cdf84df4b57a", "name": "Dark Jacket", "category": "Outerwear", (reason": "polish"})]
}`

	got, _ := parseOutfitSuggestion(input)
	assert.GreaterOrEqual(t, len(got.Items), 3)
	found := map[string]bool{}
	for _, item := range got.Items {
		found[item.ID] = true
	}
	assert.True(t, found["7215004f-a671-4f64-a030-0f3f802d2277"])
	assert.True(t, found["9da7ff79-0e11-4730-93aa-d0347b68ada0"])
	assert.True(t, found["68f09188-7e65-4f3c-9359-e5f98cc047a6"])
}

func TestParseOutfitRating(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  OutfitRating
	}{
		{
			name:  "valid json",
			input: `{"score": 8, "feedback": "Great combo", "strengths": ["Good colors"], "improvements": ["Add a belt"]}`,
			want: OutfitRating{
				Score:        8,
				Feedback:     "Great combo",
				Strengths:    []string{"Good colors"},
				Improvements: []string{"Add a belt"},
			},
		},
		{
			name:  "code fenced",
			input: "```json\n{\"score\": 7, \"feedback\": \"Nice\", \"strengths\": [\"A\"], \"improvements\": [\"B\"]}\n```",
			want: OutfitRating{
				Score:        7,
				Feedback:     "Nice",
				Strengths:    []string{"A"},
				Improvements: []string{"B"},
			},
		},
		{
			name:  "no json returns default",
			input: "I cannot rate this",
			want:  defaultOutfitRating(),
		},
		{
			name:  "empty string returns default",
			input: "",
			want:  defaultOutfitRating(),
		},
		{
			name:  "invalid json returns default",
			input: "{not valid}",
			want:  defaultOutfitRating(),
		},
		{
			name:  "null arrays default to empty slices",
			input: `{"score": 5, "feedback": "ok", "strengths": null, "improvements": null}`,
			want: OutfitRating{
				Score:        5,
				Feedback:     "ok",
				Strengths:    []string{},
				Improvements: []string{},
			},
		},
		{
			name:  "score clamped to 10",
			input: `{"score": 15, "feedback": "too high", "strengths": [], "improvements": []}`,
			want: OutfitRating{
				Score:        10,
				Feedback:     "too high",
				Strengths:    []string{},
				Improvements: []string{},
			},
		},
		{
			name:  "negative score clamped to 0",
			input: `{"score": -3, "feedback": "too low", "strengths": [], "improvements": []}`,
			want: OutfitRating{
				Score:        0,
				Feedback:     "too low",
				Strengths:    []string{},
				Improvements: []string{},
			},
		},
		{
			name:  "harmony with mixed ref forms",
			input: `{"score": 7, "feedback": "ok", "harmony": {"score": 12.4, "scheme": "Split-Complementary", "reason": " Calm ", "palette": [{"ref": 1, "colour": "navy"}, {"ref": "#2", "colour": "rust"}, {"ref": "x", "colour": "red"}], "swaps": [{"ref": "3", "hint": "Try white"}]}}`,
			want: OutfitRating{
				Score: 7, Feedback: "ok", Strengths: []string{}, Improvements: []string{},
				Harmony: &RatingHarmony{
					Score: 10, Scheme: "split_complementary", Reason: "Calm",
					Palette: []HarmonyColour{{Ref: 1, Colour: "navy"}, {Ref: 2, Colour: "rust"}, {Ref: 0, Colour: "red"}},
					Swaps:   []HarmonySwap{{Ref: 3, Hint: "Try white"}},
				},
			},
		},
		{
			name:  "unknown scheme maps to none and negative harmony clamps",
			input: `{"score": 4, "feedback": "ok", "harmony": {"score": -2, "scheme": "rainbow"}}`,
			want: OutfitRating{
				Score: 4, Feedback: "ok", Strengths: []string{}, Improvements: []string{},
				Harmony: &RatingHarmony{Score: 0, Scheme: "none"},
			},
		},
		{
			name:  "harmony without a score is dropped",
			input: `{"score": 4, "feedback": "ok", "harmony": {"scheme": "analogous"}}`,
			want:  OutfitRating{Score: 4, Feedback: "ok", Strengths: []string{}, Improvements: []string{}},
		},
		{
			name:  "malformed harmony keeps the rating",
			input: `{"score": 4, "feedback": "ok", "harmony": "lovely"}`,
			want:  OutfitRating{Score: 4, Feedback: "ok", Strengths: []string{}, Improvements: []string{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _ := parseOutfitRating(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseProductExtract(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  ProductExtract
	}{
		{
			name:  "full extract",
			input: `{"name": "Navy Chinos", "brand": "Mr Marvis", "category": "Bottoms", "color": "Navy", "description": "Slim chinos.", "materials": [{"name": "Cotton", "percent": 98}, {"name": " Elastane ", "percent": 2}, {"name": " "}]}`,
			want:  ProductExtract{Name: "Navy Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy", Description: "Slim chinos.", Materials: []ProductMaterial{{Name: "Cotton", Percent: intPtr(98)}, {Name: "Elastane", Percent: intPtr(2)}}},
		},
		{
			name:  "care and material part",
			input: `{"name": "Chinos", "materials": [{"name": "Cotton", "part": " Shell "}], "washing_details": " Machine wash cold. "}`,
			want:  ProductExtract{Name: "Chinos", Materials: []ProductMaterial{{Name: "Cotton", Part: "Shell"}}, WashingDetails: "Machine wash cold."},
		},
		{
			name:  "care preserves ordered text and falls back on unknown kind",
			input: `{"care_instructions":[{"kind":"machine_wash","text":"Machine wash inside out at max 30°C","max_temp_c":30},{"kind":"unlisted","text":"Reshape while damp"},{"kind":"other","text":" "}]}`,
			want:  ProductExtract{CareInstructions: []carelabel.Instruction{{Kind: carelabel.MachineWash, Text: "Machine wash inside out at max 30°C", MaxTempC: intPtr(30)}, {Kind: carelabel.Other, Text: "Reshape while damp"}}},
		},
		{
			name:  "malformed setting does not drop product or other instructions",
			input: `{"name":"Chinos","care_instructions":[{"kind":"iron","text":"Iron","max_temp_c":"hot"},{"kind":"dry_flat","text":"Dry flat"}]}`,
			want:  ProductExtract{Name: "Chinos", CareInstructions: []carelabel.Instruction{{Kind: carelabel.Iron, Text: "Iron"}, {Kind: carelabel.DryFlat, Text: "Dry flat"}}},
		},
		{
			name:  "unspecified settings are not inferred",
			input: `{"care_instructions":[{"kind":"iron","text":"Iron","heat":"high"},{"kind":"dry_flat","text":"Dry flat","shade":true},{"kind":"machine_wash","text":"Wash at 30°C","max_temp_c":30}]}`,
			want:  ProductExtract{CareInstructions: []carelabel.Instruction{{Kind: carelabel.Iron, Text: "Iron"}, {Kind: carelabel.DryFlat, Text: "Dry flat"}, {Kind: carelabel.MachineWash, Text: "Wash at 30°C"}}},
		},
		{
			name:  "invalid category is dropped",
			input: `{"name": "Scarf", "category": "Hats", "color": "Red"}`,
			want:  ProductExtract{Name: "Scarf", Color: "Red"},
		},
		{
			name:  "code fence",
			input: "```json\n{\"category\": \"Outerwear\", \"materials\": [{\"name\": \"Wool\"}]}\n```",
			want:  ProductExtract{Category: "Outerwear", Materials: []ProductMaterial{{Name: "Wool"}}},
		},
		{
			name:  "garbage",
			input: "no json here",
			want:  ProductExtract{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _ := parseProductExtract(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func intPtr(n int) *int {
	return &n
}

func TestParseWantFitLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "valid json", input: `{"line": "Goes with your neutral tees"}`, want: "Goes with your neutral tees"},
		{name: "code fenced", input: "```json\n{\"line\": \"Fills a gap: a warm coat\"}\n```", want: "Fills a gap: a warm coat"},
		{name: "collapses whitespace", input: `{"line": "  Goes   with\njeans  "}`, want: "Goes with jeans"},
		{name: "empty line", input: `{"line": ""}`, wantErr: true},
		{name: "garbage", input: "not json", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseWantFitLine(tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
