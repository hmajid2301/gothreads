package ai

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitSchemaStringsMatchDataModels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		v    any
	}{
		{"analyze result", AnalyzeResult{}},
		{"style match", StyleMatchResult{}},
		{"outfit suggestion", OutfitSuggestion{}},
		{"outfit rating", plainOutfitRating{}},
		{"vision outfit rating", visionOutfitRating{}},
		{"wardrobe analysis", WardrobeAnalysis{}},
		{"product extract", ProductExtract{}},
		{"care tips", careTips{}},
		{"outfit name", OutfitName{}},
		{"gap ranking", gapRanking{}},
		{"taste summary", tasteSummary{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var schema map[string]any
			require.NoError(t, json.Unmarshal([]byte(schemaString(tt.v)), &schema))

			assert.Equal(t, "object", schema["type"])

			props, ok := schema["properties"].(map[string]any)
			require.True(t, ok, "schema must expose properties")
			assert.NotEmpty(t, props)

			if ap, ok := schema["additionalProperties"].(bool); ok {
				assert.False(t, ap, "schema must not allow extra fields")
			}

			required, ok := schema["required"].([]any)
			require.True(t, ok, "schema must list required fields")
			assert.Len(t, required, len(props), "every property must be required")
		})
	}
}
