package ai

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gothreads/internal/service/carelabel"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/formality"
	"gothreads/internal/service/patterns"
)

type analyzeResultJSON struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Category    string          `json:"category"`
	Color       color           `json:"color"`
	ColorSwatch string          `json:"color_swatch"`
	Brand       string          `json:"brand"`
	Tags        []string        `json:"tags"`
	Materials   json.RawMessage `json:"materials"`
	Care        json.RawMessage `json:"care_instructions"`
	Formality   string          `json:"formality"`
	Pattern     string          `json:"pattern"`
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

func parseAnalyzeResult(response string) (AnalyzeResult, bool) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return defaultAnalyzeResult(), false
	}

	var raw analyzeResultJSON
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return defaultAnalyzeResult(), false
	}

	tags := raw.Tags
	if tags == nil {
		tags = []string{}
	}

	var materialEntries []json.RawMessage
	_ = json.Unmarshal(raw.Materials, &materialEntries)
	var materials []ProductMaterial
	for _, entry := range materialEntries {
		var material ProductMaterial
		_ = json.Unmarshal(entry, &material)
		if strings.TrimSpace(material.Name) != "" {
			materials = append(materials, material)
		}
	}

	return AnalyzeResult{
		Name:             raw.Name,
		Description:      raw.Description,
		Category:         raw.Category,
		Color:            raw.Color.String(),
		ColorSwatch:      pickSwatch(raw.ColorSwatch),
		Brand:            raw.Brand,
		Tags:             tags,
		Materials:        materials,
		CareInstructions: parseCareInstructions(raw.Care),
		Formality:        pickFormality(raw.Formality),
		Pattern:          pickPattern(raw.Pattern),
	}, true
}

func pickPattern(suggested string) string {
	v, _ := patterns.Parse(suggested)
	return v
}

func pickFormality(suggested string) string {
	v, _ := formality.Parse(suggested)
	return v
}

func pickSwatch(suggested string) string {
	suggested = strings.TrimSpace(suggested)
	for _, s := range colours.Swatches {
		if strings.EqualFold(s, suggested) {
			return s
		}
	}
	return ""
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

func extractJSONObject(response string) (string, bool) {
	cleaned := stripCodeFences(response)
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return "", false
	}
	return cleaned[start : end+1], true
}

func parseStyleMatchResult(response string) (StyleMatchResult, bool) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return StyleMatchResult{MatchingItems: []MatchedItem{}}, false
	}

	var raw struct {
		MatchingItems []MatchedItem `json:"matching_items"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil || raw.MatchingItems == nil {
		return StyleMatchResult{MatchingItems: []MatchedItem{}}, false
	}

	return StyleMatchResult{MatchingItems: raw.MatchingItems}, true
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

func parseOutfitRating(response string) (OutfitRating, bool) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return defaultOutfitRating(), false
	}

	var raw OutfitRating
	wire := struct {
		*OutfitRating
		Score   *int            `json:"score"`
		Harmony json.RawMessage `json:"harmony"`
	}{OutfitRating: &raw}
	if err := json.Unmarshal([]byte(jsonStr), &wire); err != nil || wire.Score == nil || strings.TrimSpace(raw.Feedback) == "" {
		return defaultOutfitRating(), false
	}
	raw.Score = *wire.Score
	raw.Harmony = parseRatingHarmony(wire.Harmony)

	if raw.Strengths == nil {
		raw.Strengths = []string{}
	}
	if raw.Improvements == nil {
		raw.Improvements = []string{}
	}

	if raw.Score < 0 {
		raw.Score = 0
	}
	if raw.Score > 10 {
		raw.Score = 10
	}

	return raw, true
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

func parseOutfitSuggestion(response string) (OutfitSuggestion, bool) {
	cleaned := stripCodeFences(response)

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
					return raw, true
				}
				return extractItemsByID(after[start : end+1]), false
			}
		}
	}

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start == -1 || end == -1 || end < start {
		return OutfitSuggestion{Items: []SuggestedItem{}}, false
	}

	jsonStr := cleaned[start : end+1]
	var raw OutfitSuggestion
	if err := json.Unmarshal([]byte(jsonStr), &raw); err == nil {
		if raw.Items == nil {
			raw.Items = []SuggestedItem{}
		}
		return raw, true
	}

	return extractItemsByID(jsonStr), false
}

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

		objStart := strings.LastIndex(blob[:loc[0]], "{")
		if objStart == -1 {
			continue
		}

		end := findBalancedBrace(blob, objStart)
		if end == -1 {
			continue
		}

		candidate := blob[objStart : end+1]

		var item SuggestedItem
		if err := json.Unmarshal([]byte(candidate), &item); err == nil && item.ID == id {
			items = append(items, item)
			continue
		}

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

func parseWardrobeAnalysis(response string) (WardrobeAnalysis, bool) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return WardrobeAnalysis{}, false
	}

	var raw WardrobeAnalysis
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return WardrobeAnalysis{}, false
	}
	if raw.Summary == "" && len(raw.MissingItems) == 0 && len(raw.Strengths) == 0 && len(raw.Tips) == 0 {
		return WardrobeAnalysis{}, false
	}
	return raw, true
}

func parseProductExtract(response string) (ProductExtract, bool) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return ProductExtract{}, false
	}

	var raw ProductExtract
	wire := struct {
		*ProductExtract
		Care json.RawMessage `json:"care_instructions"`
	}{ProductExtract: &raw}
	if err := json.Unmarshal([]byte(jsonStr), &wire); err != nil {
		return ProductExtract{}, false
	}

	if !validCategory(raw.Category) {
		raw.Category = ""
	}
	raw.Name = strings.TrimSpace(raw.Name)
	raw.Brand = strings.TrimSpace(raw.Brand)
	raw.Category = strings.TrimSpace(raw.Category)
	raw.Color = strings.TrimSpace(raw.Color)
	raw.Description = strings.TrimSpace(raw.Description)
	raw.WashingDetails = strings.TrimSpace(raw.WashingDetails)
	materials := raw.Materials[:0]
	for _, m := range raw.Materials {
		m.Name = strings.TrimSpace(m.Name)
		m.Part = strings.TrimSpace(m.Part)
		if m.Name != "" {
			materials = append(materials, m)
		}
	}
	raw.Materials = materials
	raw.CareInstructions = parseCareInstructions(wire.Care)
	raw.Formality = pickFormality(raw.Formality)
	raw.Pattern = pickPattern(raw.Pattern)
	return raw, true
}

func parseCareInstructions(raw json.RawMessage) []carelabel.Instruction {
	var care []carelabel.Instruction
	var entries []json.RawMessage
	_ = json.Unmarshal(raw, &entries)
	for _, entry := range entries {
		var instruction carelabel.Instruction
		_ = json.Unmarshal(entry, &instruction)
		checkCareSettings(&instruction)
		rows, err := carelabel.Normalize([]carelabel.Instruction{instruction})
		if err != nil {
			rows, err = carelabel.Normalize([]carelabel.Instruction{{Kind: carelabel.Other, Text: instruction.Text}})
			if err != nil {
				continue
			}
		}
		care = append(care, rows[0])
		if len(care) == carelabel.MaxInstructions {
			break
		}
	}
	return care
}

var (
	careHeatSetting  = regexp.MustCompile(`\b(low|medium|high)\s+(?:heat|temperature)\b|\btumble dry (low|medium|high)\b`)
	careShadeSetting = regexp.MustCompile(`\bin (?:the )?shade\b`)
)

func checkCareSettings(row *carelabel.Instruction) {
	text := strings.ToLower(strings.Join(strings.Fields(row.Text), " "))
	heat := careHeatSetting.FindStringSubmatch(text)
	if heat == nil || string(row.Heat) != fmt.Sprintf("%s%s", heat[1], heat[2]) {
		row.Heat = ""
	}
	if row.MaxTempC != nil {
		limit := regexp.MustCompile(fmt.Sprintf(`\b(?:max(?:imum)?\.?\s*(?:of\s+)?|(?:at most|up to)\s+)%d\s*°?\s*c\b`, *row.MaxTempC))
		if !limit.MatchString(text) {
			row.MaxTempC = nil
		}
	}
	row.Shade = row.Shade && careShadeSetting.MatchString(text)
}

func validCategory(category string) bool {
	switch category {
	case "Tops", "Bottoms", "Shoes", "Outerwear", "Accessories", "Dresses":
		return true
	}
	return false
}

const maxCareTips = 4

func parseCareTips(response string) ([]string, error) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return nil, ErrUnparsableResponse
	}

	var raw struct {
		Tips []string `json:"tips"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnparsableResponse, err)
	}

	tips := make([]string, 0, maxCareTips)
	for _, tip := range raw.Tips {
		tip = strings.Join(strings.Fields(tip), " ")
		if tip == "" {
			continue
		}
		tips = append(tips, tip)
		if len(tips) == maxCareTips {
			break
		}
	}
	if len(tips) == 0 {
		return nil, ErrUnparsableResponse
	}
	return tips, nil
}

func parseWantFitLine(response string) (string, error) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return "", ErrUnparsableResponse
	}

	var raw struct {
		Line string `json:"line"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnparsableResponse, err)
	}

	line := strings.Join(strings.Fields(raw.Line), " ")
	if line == "" {
		return "", ErrUnparsableResponse
	}
	return line, nil
}
