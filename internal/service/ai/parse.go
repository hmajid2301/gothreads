package ai

import (
	"encoding/json"
	"regexp"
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

func parseOutfitRating(response string) OutfitRating {
	cleaned := stripCodeFences(response)

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return defaultOutfitRating()
	}

	jsonStr := cleaned[start : end+1]

	var raw OutfitRating
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return defaultOutfitRating()
	}

	if raw.Strengths == nil {
		raw.Strengths = []string{}
	}
	if raw.Improvements == nil {
		raw.Improvements = []string{}
	}

	// Clamp score to 0-10
	if raw.Score < 0 {
		raw.Score = 0
	}
	if raw.Score > 10 {
		raw.Score = 10
	}

	return raw
}

func defaultOutfitRating() OutfitRating {
	return OutfitRating{
		Score:        0,
		Feedback:     "Unable to rate outfit",
		Strengths:    []string{},
		Improvements: []string{},
	}
}

var itemIDRe = regexp.MustCompile(`"id"\s*:\s*"([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})"`)

func parseOutfitSuggestion(response string) OutfitSuggestion {
	cleaned := stripCodeFences(response)

	// Try the JSON: sentinel first — extract balanced {…} and unmarshal
	if _, after, ok := strings.Cut(cleaned, "JSON:"); ok {
		after := after
		start := strings.Index(after, "{")
		if start != -1 {
			end := findBalancedBrace(after, start)
			if end != -1 {
				jsonStr := after[start : end+1]
				var raw OutfitSuggestion
				if err := json.Unmarshal([]byte(jsonStr), &raw); err == nil {
					if raw.Items == nil {
						raw.Items = []SuggestedItem{}
					}
					return raw
				}
				// Balanced object didn't parse — fall through to extract items by ID
				return extractItemsByID(after[start : end+1])
			}
		}
	}

	// Fallback: try normal brace-matching for old-format responses
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return OutfitSuggestion{Items: []SuggestedItem{}}
	}

	jsonStr := cleaned[start : end+1]
	var raw OutfitSuggestion
	if err := json.Unmarshal([]byte(jsonStr), &raw); err == nil {
		if raw.Items == nil {
			raw.Items = []SuggestedItem{}
		}
		return raw
	}

	return extractItemsByID(jsonStr)
}

// extractItemsByID finds all UUID-like "id" values in a blob and tries to
// parse item objects around them. Handles malformed JSON (missing quotes,
// repeated keys, template leftovers) by extracting each item individually.
func extractItemsByID(blob string) OutfitSuggestion {
	seen := make(map[string]bool)
	var items []SuggestedItem

	locs := itemIDRe.FindAllStringSubmatchIndex(blob, -1)
	for _, loc := range locs {
		if len(loc) < 4 {
			continue
		}
		idStart := loc[2]
		idEnd := loc[3]
		id := blob[idStart:idEnd]

		if seen[id] {
			continue
		}
		seen[id] = true

		// Walk backwards from the id to find the nearest {
		objStart := strings.LastIndex(blob[:loc[0]], "{")
		if objStart == -1 {
			continue
		}

		// Walk forward to find the balanced }
		end := findBalancedBrace(blob, objStart)
		if end == -1 {
			continue
		}

		candidate := blob[objStart : end+1]

		// Try direct unmarshal
		var item SuggestedItem
		if err := json.Unmarshal([]byte(candidate), &item); err == nil && item.ID == id {
			items = append(items, item)
			continue
		}

		// Malformed JSON — try to extract fields with regex
		item = SuggestedItem{ID: id}
		if m := regexp.MustCompile(`"name"\s*:\s*"([^"]*)"`).FindStringSubmatch(candidate); len(m) > 1 {
			item.Name = m[1]
		}
		if m := regexp.MustCompile(`"category"\s*:\s*"([^"]*)"`).FindStringSubmatch(candidate); len(m) > 1 {
			item.Category = m[1]
		}
		if m := regexp.MustCompile(`"reason"\s*:\s*"?([^"}\n]+)"?`).FindStringSubmatch(candidate); len(m) > 1 {
			item.Reason = strings.TrimSpace(m[1])
		}
		items = append(items, item)
	}

	if len(items) == 0 {
		return OutfitSuggestion{Items: []SuggestedItem{}}
	}

	return OutfitSuggestion{Items: items}
}

// findBalancedBrace finds the closing } that balances the opening { at position start.
func findBalancedBrace(s string, start int) int {
	depth := 0
	inString := false
	escape := false
	for i := start; i < len(s); i++ {
		if escape {
			escape = false
			continue
		}
		switch s[i] {
		case '\\':
			if inString {
				escape = true
			}
		case '"':
			inString = !inString
		case '{':
			if !inString {
				depth++
			}
		case '}':
			if !inString {
				depth--
				if depth == 0 {
					return i
				}
			}
		}
	}
	return -1
}

// parseWardrobeAnalysis is false when the response holds no usable analysis.
func parseWardrobeAnalysis(response string) (WardrobeAnalysis, bool) {
	cleaned := stripCodeFences(response)

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return WardrobeAnalysis{}, false
	}

	var raw WardrobeAnalysis
	if err := json.Unmarshal([]byte(cleaned[start:end+1]), &raw); err != nil {
		return WardrobeAnalysis{}, false
	}
	if raw.Summary == "" && len(raw.MissingItems) == 0 && len(raw.Strengths) == 0 && len(raw.Tips) == 0 {
		return WardrobeAnalysis{}, false
	}
	return raw, true
}
