package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemDetail(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	leftOn := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	active := service.Item{ID: itemID, Name: "Tee", Category: "Tops", AcquiredOn: &acquired, Price: &service.Money{Minor: 4500, Currency: "EUR"}}
	archived := service.Item{
		ID: itemID, Name: "Tee", Category: "Tops", Archived: true, ArchivedNote: "Vinted buyer",
		Archive: service.ArchiveDetails{Destination: "sold", Why: "doesnt_fit", Amount: &service.Money{Minor: 3500, Currency: "GBP"}, LeftOn: &leftOn},
	}

	tests := []struct {
		name      string
		item      service.Item
		want      []string
		missing   []string
		wantCount map[string]int
	}{
		{
			name: "archive mode",
			item: active,
			want: []string{
				`name="then" value="wardrobe"`, ">Archive item</h2>", `x-show="dest === &#39;sold&#39; || dest === &#39;returned&#39;" x-cloak`,
				`name="left_on" value="2026-12-24" max="2026-12-24" min="2024-03-15"`, `<option value="EUR" selected>`,
				"Anything else? (optional)", "Where you sold it, who has it now…", "Where did it go?", "Why?",
			},
			missing:   []string{"Edit archive details", ">Save"},
			wantCount: map[string]int{`type="radio" name="destination"`: 8, `type="radio" name="why"`: 6},
		},
		{
			name: "edit mode is prefilled",
			item: archived,
			want: []string{
				`name="then" value="item"`, ">Edit archive details</h2>", `name="destination" value="sold" checked`, `name="why" value="doesnt_fit" checked`,
				`name="left_on" value="2026-12-03"`, `<option value="GBP" selected>`, ">Vinted buyer</textarea>", "Save",
				`&#34;amount&#34;:&#34;35.00&#34;`,
			},
			missing: []string{"It will be hidden from your wardrobe"},
		},
		{
			name: "archived header shows the badge line",
			item: archived,
			want: []string{"data-archive-details", "Sold · £35</span>", "· Left 3 Dec 2026", "· Doesn&#39;t fit</span>", "Vinted buyer</p>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetailPage(pages.ItemDetailInput{Item: tt.item, Today: "2026-12-24"}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			for s, n := range tt.wantCount {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
		})
	}
}

func TestUnitInsights(t *testing.T) {
	t.Parallel()

	leaving := &service.LeavingSummary{
		Count:     3,
		Recovered: []service.Money{{Minor: 12000, Currency: "GBP"}, {Minor: 3000, Currency: "EUR"}},
		ByDest:    []service.ReasonCount{{Value: "sold", Label: "Sold", Count: 2}, {Value: "none", Label: "No destination", Count: 1}},
		ByWhy:     []service.ReasonCount{{Value: "doesnt_fit", Label: "Doesn't fit", Count: 3}},
		KeptDays:  []service.CategoryKept{{Category: "Outerwear", AvgDays: 487, Count: 1}, {Category: "Tops", AvgDays: 21, Count: 2}},
		AvgWears:  4.5, LeftUnworn: 1,
	}
	noMoney := *leaving
	noMoney.Recovered = nil

	tests := []struct {
		name    string
		leaving *service.LeavingSummary
		want    []string
		missing []string
	}{
		{
			name:    "leaving card renders after the ghosts",
			leaving: leaving,
			want: []string{
				"Leaving the wardrobe", "3 items left", "Recovered £120 · €30", `data-leaving-dest="sold"`, `data-leaving-dest="none"`, "No destination",
				`data-leaving-why="doesnt_fit"`, "Kept on average:", "1 yr 4 mo (1 item)", "3 wk (2 items)", "Doesn&#39;t fit <b class=\"text-foreground\">3</b>", "Worn 4.5 times on average before leaving", "1 left unworn",
			},
		},
		{
			name:    "no money hides recovered",
			leaving: &noMoney,
			want:    []string{"Leaving the wardrobe"},
			missing: []string{"Recovered"},
		},
		{
			name:    "no leaving hides the card",
			missing: []string{"Leaving the wardrobe", `id="leaving"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Insights(pages.InsightsView{Insights: service.Insights{Range: service.InsightsRange90d, Leaving: tt.leaving}}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			if tt.leaving != nil {
				ghosts, leavingAt := strings.Index(html, `id="closet-ghosts"`), strings.Index(html, `id="leaving"`)
				require.NotEqual(t, -1, ghosts)
				assert.Greater(t, leavingAt, ghosts, fmt.Sprintf("leaving card at %d should follow ghosts at %d", leavingAt, ghosts))
			}
		})
	}
}
