package service

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/carelabel"
)

func TestUnitDetailsComplete(t *testing.T) {
	t.Parallel()

	hundred := 100
	full := ProductDetails{
		Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy", Description: "Slim chinos.",
		Materials:        []Material{{Name: "Cotton", Percent: &hundred}},
		CareInstructions: []carelabel.Instruction{{Kind: carelabel.DoNotTumbleDry, Text: "Do not tumble dry"}},
	}
	withFormality := full
	withFormality.Formality = "smart_casual"

	tests := []struct {
		name    string
		details ProductDetails
		want    bool
	}{
		{name: "complete without formality is not complete", details: full},
		{name: "complete with formality", details: withFormality, want: true},
		{name: "empty", details: ProductDetails{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, detailsComplete(tt.details))
		})
	}
}

func TestUnitMergeProductExtract(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		details ProductDetails
		extract ai.ProductExtract
		want    string
	}{
		{name: "fills an empty formality", extract: ai.ProductExtract{Formality: "smart"}, want: "smart"},
		{name: "keeps an existing formality", details: ProductDetails{Formality: "casual"}, extract: ai.ProductExtract{Formality: "formal"}, want: "casual"},
		{name: "ignores an unknown value", extract: ai.ProductExtract{Formality: "loud"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			details := tt.details
			mergeProductExtract(&details, tt.extract)

			assert.Equal(t, tt.want, details.Formality)
		})
	}
}

func TestUnitMergeProductExtractPattern(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		details ProductDetails
		extract ai.ProductExtract
		want    string
	}{
		{name: "fills an empty pattern", extract: ai.ProductExtract{Pattern: "check"}, want: "check"},
		{name: "keeps an existing pattern", details: ProductDetails{Pattern: "stripes"}, extract: ai.ProductExtract{Pattern: "check"}, want: "stripes"},
		{name: "ignores an unknown value", extract: ai.ProductExtract{Pattern: "spotted"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			details := tt.details
			mergeProductExtract(&details, tt.extract)

			assert.Equal(t, tt.want, details.Pattern)
		})
	}
}
