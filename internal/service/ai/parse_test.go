package ai

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseAnalyzeResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		want     AnalyzeResult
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
			got := parseAnalyzeResult(tt.input)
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
			got := parseStyleMatchResult(tt.input)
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
