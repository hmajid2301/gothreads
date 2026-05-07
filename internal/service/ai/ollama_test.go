package ai

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStripDataURIPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"data uri prefix", "data:image/png;base64,abc123", "abc123"},
		{"no prefix", "abc123", "abc123"},
		{"empty string", "", ""},
		{"comma but no data prefix", "hello,world", "hello,world"},
		{"data uri jpeg", "data:image/jpeg;base64,/9j/4AAQ", "/9j/4AAQ"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, stripDataURIPrefix(tt.input))
		})
	}
}

func TestNewOllamaClient(t *testing.T) {
	t.Parallel()

	client := NewOllamaClient("http://localhost:11434/", "llava:7b", "llama3:8b", nil)
	assert.NotNil(t, client)
	assert.Equal(t, "llava:7b", client.visionModel)
	assert.Equal(t, "llama3:8b", client.textModel)
}

func TestNewOllamaClient_TrailingSlash(t *testing.T) {
	t.Parallel()

	client := NewOllamaClient("http://localhost:11434///", "llava:7b", "llama3:8b", nil)
	assert.NotNil(t, client)
}

func TestItemSummary_Fields(t *testing.T) {
	t.Parallel()

	item := ItemSummary{
		ID:       "abc-123",
		Name:     "Blue Shirt",
		Category: "Tops",
		Color:    "Blue",
		Brand:    "Uniqlo",
	}
	assert.Equal(t, "abc-123", item.ID)
	assert.Equal(t, "Blue Shirt", item.Name)
}

func TestAnalyzeResult_Fields(t *testing.T) {
	t.Parallel()

	result := AnalyzeResult{
		Name:        "Shirt",
		Description: "A shirt",
		Category:    "Tops",
		Color:       "Blue",
		Brand:       "Uniqlo",
		Tags:        []string{"casual"},
	}
	assert.Equal(t, "Shirt", result.Name)
	assert.Equal(t, []string{"casual"}, result.Tags)
}
