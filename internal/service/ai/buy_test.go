package ai

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitBuildPurchasePrompt(t *testing.T) {
	t.Parallel()

	pairable := make([]PurchaseItem, 40)
	for i := range pairable {
		pairable[i] = PurchaseItem{ID: fmt.Sprintf("pair-%02d", i), Name: "Item", Category: "Bottoms", Colour: "Navy"}
	}
	base := PurchaseInput{
		Product: PurchaseProduct{
			Title: "Oxford Shirt", Brand: "Uniqlo", Category: "Tops", Price: "29.90 GBP",
			Materials: "100% cotton", Description: "Button-down oxford",
		},
		Measurements:  []string{"Chest: 100 cm", "Neck: 39 cm"},
		MySizes:       []string{"Tops, Uniqlo: M (letter)"},
		SizeHints:     []string{"Your Uniqlo tops are M"},
		SameCategory:  []PurchaseItem{{ID: "same-1", Name: "Blue Oxford", Category: "Tops", Colour: "Blue", Brand: "J.Crew", Wears: 14, CostPerWear: "4.21 GBP"}},
		Pairable:      pairable,
		Money:         PurchaseMoney{ExpectedWears: 9.5, CostPerWear: "3.15 GBP", CategoryAvgWears: 9.5, WardrobeAvgWears: 6},
		TopCategories: []string{"Tops", "Shoes"},
	}

	tests := []struct {
		name      string
		mutate    func(*PurchaseInput)
		want      []string
		notWant   []string
		pairCount int
	}{
		{
			name: "chart, sizes, money and ids are all included",
			mutate: func(in *PurchaseInput) {
				in.Product.SizeChart = "Size | Chest\nM | 96-104"
			},
			want: []string{
				"Oxford Shirt", "Uniqlo", "29.90 GBP", "Size | Chest\nM | 96-104",
				"Chest: 100 cm", "Tops, Uniqlo: M (letter)", "Your Uniqlo tops are M",
				"[same-1] Blue Oxford", "worn 14", "4.21 GBP",
				"Expected wears: 9.5", "Expected cost per wear: 3.15 GBP",
			},
			notWant:   []string{"SIZE CHART:\nNO SIZE CHART FOUND"},
			pairCount: maxPurchasePairable,
		},
		{
			name: "missing chart, price and sizes are spelled out",
			mutate: func(in *PurchaseInput) {
				in.Product.Price = ""
				in.Money.CostPerWear = ""
				in.Measurements = nil
				in.MySizes = nil
			},
			want:      []string{"NO SIZE CHART FOUND", "Price: unknown", "Expected cost per wear: unknown", "Measurements: none recorded", "Usual sizes: none recorded"},
			notWant:   []string{"new outfit combinations"},
			pairCount: maxPurchasePairable,
		},
		{
			name: "exact new outfit count",
			mutate: func(in *PurchaseInput) {
				in.NewOutfits, in.NewOutfitsKnown = 12, true
			},
			want:      []string{"Adding this would make 12 new outfit combinations\n"},
			notWant:   []string{"upper bound"},
			pairCount: maxPurchasePairable,
		},
		{
			name: "upper bound when formality is unknown",
			mutate: func(in *PurchaseInput) {
				in.NewOutfits, in.NewOutfitsUpperBound, in.NewOutfitsKnown = 0, true, true
			},
			want:      []string{"Adding this would make 0 new outfit combinations (an upper bound when formality is unknown)"},
			pairCount: maxPurchasePairable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := base
			tt.mutate(&in)
			prompt := buildPurchasePrompt(in)
			for _, s := range tt.want {
				assert.Contains(t, prompt, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, prompt, s)
			}
			assert.Equal(t, tt.pairCount, strings.Count(prompt, "[pair-"))
		})
	}
}

func TestUnitParsePurchaseVerdict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		response string
		want     PurchaseVerdict
		ok       bool
	}{
		{
			name:     "plain json",
			response: `{"verdict":"buy","reason":"Fills a gap","size":{"value":"M","system":"letter","confidence":"high","why":"Chest 100 sits in M"},"pairs_with":["a"],"similar_to":[],"notes":["Wash cold"]}`,
			want: PurchaseVerdict{
				Verdict: "buy", Reason: "Fills a gap",
				Size:      PurchaseSize{Value: "M", System: "letter", Confidence: "high", Why: "Chest 100 sits in M"},
				PairsWith: []string{"a"}, SimilarTo: []string{}, Notes: []string{"Wash cold"},
			},
			ok: true,
		},
		{
			name:     "fenced with prose",
			response: "Here you go:\n```json\n{\"verdict\":\"skip\",\"reason\":\"Duplicate\"}\n```",
			want:     PurchaseVerdict{Verdict: "skip", Reason: "Duplicate"},
			ok:       true,
		},
		{name: "not json", response: "I think you should buy it", ok: false},
		{name: "missing verdict", response: `{"reason":"x"}`, ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := parsePurchaseVerdict(tt.response)
			assert.Equal(t, tt.ok, ok)
			if tt.ok {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}
