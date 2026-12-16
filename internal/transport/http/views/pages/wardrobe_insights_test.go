package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWardrobeInsights(t *testing.T) {
	t.Parallel()

	gbp := "GBP"
	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Leather Boots", Category: "Shoes", WearCount: 4, Price: &service.Money{Minor: 4000, Currency: gbp}, Laundry: service.Laundry{WearsSinceWash: 4, Threshold: 2}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops", WearCount: 2, Price: &service.Money{Minor: 1000, Currency: gbp}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Unworn Tee", Category: "Tops", WearCount: 0, Price: &service.Money{Minor: 2000, Currency: gbp}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Unpriced Jeans", Category: "Bottoms", WearCount: 3},
	}

	tests := []struct {
		name    string
		view    pages.WardrobeInsightsView
		want    []string
		notWant []string
		counts  map[string]int
		inOrder [][2]string
	}{
		{
			name: "empty wardrobe",
			want: []string{
				"<!doctype html>",
				`href="/items/new"`,
				`href="/wardrobe"`,
				`href="/wardrobe/analysis"`,
				`aria-current="page"`,
				"Spent",
				"Avg cost / wear",
				"Wears",
				"Due a wash",
				"Cost per wear",
				"Add prices and log wears to see cost per wear.",
				"By category",
				"Add items to see your category breakdown.",
				"Analyse my wardrobe",
			},
			notWant: []string{`data-cost-per-wear-row`, `data-category-row`, "Wears by occasion"},
			counts:  map[string]int{">—</p>": 2, ">0</p>": 2},
		},
		{
			name: "populated wardrobe",
			view: pages.WardrobeInsightsView{
				Stats:       service.SummarizeWardrobe(items),
				CostPerWear: service.CostPerWear(items),
				DueCount:    len(service.DueForWash(items, len(items))),
				Analysis: service.WardrobeAnalysisState{
					Status:    service.WardrobeAnalysisDone,
					Result:    ai.WardrobeAnalysis{Summary: "Solid basics."},
					UpdatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
				},
			},
			want: []string{
				"70.00",
				"GBP",
				"11.67",
				">9</p>",
				">1</p>",
				"40.00 GBP · worn 4×",
				"10.00 GBP · worn 2×",
				`style="width: 100%;"`,
				`style="width: 50%;"`,
				"2 items · 2 wears",
				"1 item · 4 wears",
				"1 item · 3 wears",
				"Solid basics.",
				"2 Dec 2026 10:00",
			},
			notWant: []string{"Unworn Tee", "Unpriced Jeans"},
			inOrder: [][2]string{{"Leather Boots", "Blue Tee"}},
		},
		{
			name: "wears by occasion",
			view: pages.WardrobeInsightsView{Occasions: []service.OccasionCount{
				{Occasion: service.Occasion{Name: "Work"}, Count: 8},
				{Occasion: service.Occasion{Name: "Friday prayer", Archived: true}, Count: 4},
			}},
			want:    []string{"Wears by occasion", "Work", "8 wears", "Friday prayer", "4 wears", "(archived)", `href="/settings"`, `data-occasion-row`, `style="width: 100%;"`, `style="width: 50%;"`},
			inOrder: [][2]string{{"Work", "Friday prayer"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.WardrobeInsights(tt.view))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			for s, n := range tt.counts {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
			for _, pair := range tt.inOrder {
				assert.Less(t, strings.Index(html, pair[0]), strings.Index(html, pair[1]))
			}
		})
	}
}
