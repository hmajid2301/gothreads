package ai

import (
	"encoding/json"
	"strings"
)

type analyzeResultJSON struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Color       color    `json:"color"`
	Brand       string   `json:"brand"`
	Tags        []string `json:"tags"`
}

type color struct {
	value string
}

func (c *color) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		c.value = s
		return nil
	}

	var arr []string
	if err := json.Unmarshal(data, &arr); err == nil {
		c.value = strings.Join(arr, ", ")
		return nil
	}

	return nil
}

func (c color) String() string {
	return c.value
}

func parseAnalyzeResult(response string) AnalyzeResult {
	cleaned := stripCodeFences(response)

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return defaultAnalyzeResult()
	}

	jsonStr := cleaned[start : end+1]

	var raw analyzeResultJSON
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return defaultAnalyzeResult()
	}

	tags := raw.Tags
	if tags == nil {
		tags = []string{}
	}

	return AnalyzeResult{
		Name:        raw.Name,
		Description: raw.Description,
		Category:    raw.Category,
		Color:       raw.Color.String(),
		Brand:       raw.Brand,
		Tags:        tags,
	}
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

func parseStyleMatchResult(response string) StyleMatchResult {
	cleaned := stripCodeFences(response)

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return StyleMatchResult{MatchingItems: []MatchedItem{}}
	}

	jsonStr := cleaned[start : end+1]

	var raw struct {
		MatchingItems []MatchedItem `json:"matching_items"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return StyleMatchResult{MatchingItems: []MatchedItem{}}
	}

	if raw.MatchingItems == nil {
		raw.MatchingItems = []MatchedItem{}
	}

	return StyleMatchResult{MatchingItems: raw.MatchingItems}
}

func defaultAnalyzeResult() AnalyzeResult {
	return AnalyzeResult{
		Name:        "",
		Description: "Unable to analyze",
		Category:    "Unknown",
		Color:       "Unknown",
		Brand:       "",
		Tags:        []string{},
	}
}
