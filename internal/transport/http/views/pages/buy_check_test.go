package pages_test

import (
	"bytes"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitBuyCheckPanel(t *testing.T) {
	want := service.Want{
		ID: uuid.Must(uuid.NewV7()), Kind: service.WantProduct, Name: "Linen shirt", Category: "Tops",
		Links: []service.WantLink{{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/shirt"}},
	}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms", ImageURL: "https://img.example/jeans.png"}
	oxford := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford", Category: "Tops"}
	items := map[uuid.UUID]service.Item{jeans.ID: jeans, oxford.ID: oxford}
	result := func(edit func(r *service.BuyCheckResult)) *service.BuyCheckResult {
		r := service.BuyCheckResult{Verdict: service.BuyVerdictBuy, Reason: "Fills a gap.", Size: "M", SizeConfidence: service.SizeConfidenceHigh, ChartFound: true}
		if edit != nil {
			edit(&r)
		}
		return &r
	}

	for _, tt := range []struct {
		name     string
		state    service.BuyCheckState
		contains []string
		absent   []string
	}{
		{
			name:     "nothing yet",
			contains: []string{"Should I buy this?", `hx-post="/wishlist/` + want.ID.String() + `/buy-check"`},
			absent:   []string{"every 2s", "Re-check"},
		},
		{
			name:     "running polls",
			state:    service.BuyCheckState{Running: true},
			contains: []string{"Checking… usually under a minute", `hx-trigger="every 2s"`, `hx-get="/wishlist/` + want.ID.String() + `/buy-check"`},
			absent:   []string{"Should I buy this?"},
		},
		{
			name:     "buy is mint",
			state:    service.BuyCheckState{Latest: result(nil)},
			contains: []string{"bg-secondary text-ink", ">Buy<", "Fills a gap.", "Re-check", "Size: M"},
			absent:   []string{"every 2s", "Out of date", "low confidence"},
		},
		{
			name:     "maybe is butter",
			state:    service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) { r.Verdict = service.BuyVerdictMaybe })},
			contains: []string{"bg-highlight text-ink", ">Maybe<"},
		},
		{
			name:     "skip is bubblegum",
			state:    service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) { r.Verdict = service.BuyVerdictSkip })},
			contains: []string{"bg-accent text-ink", ">Skip<"},
		},
		{
			name: "needs sizes links to sizes",
			state: service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) {
				r.NeedsSizes, r.Size, r.SizeConfidence = true, "", service.SizeConfidenceNone
			})},
			contains: []string{`href="/sizes"`, "Add your sizes"},
			absent:   []string{"Size: M"},
		},
		{
			name: "low confidence without chart",
			state: service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) {
				r.SizeConfidence, r.ChartFound = service.SizeConfidenceLow, false
			})},
			contains: []string{"(low confidence: no size chart found)"},
		},
		{
			name:     "stale badge",
			state:    service.BuyCheckState{Latest: result(nil), Stale: true},
			contains: []string{"Out of date: re-check"},
		},
		{
			name:     "failed offers try again",
			state:    service.BuyCheckState{Failed: "AI couldn't check this right now."},
			contains: []string{"AI couldn&#39;t check this right now.", "Try again"},
		},
		{
			name:     "running over an older result keeps it",
			state:    service.BuyCheckState{Latest: result(nil), Running: true},
			contains: []string{"Checking…", "Fills a gap."},
		},
		{
			name: "cost per wear",
			state: service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) {
				r.CostPerWear, r.ExpectedWears = &service.Money{Minor: 500, Currency: "GBP"}, 8
				r.Checked.Category = "Tops"
			})},
			contains: []string{"≈ £5.00 per wear (similar tops worn ~8×)"},
			absent:   []string{"No price found"},
		},
		{
			name:     "no price",
			state:    service.BuyCheckState{Latest: result(nil)},
			contains: []string{"No price found"},
		},
		{
			name: "thumbnails link to items",
			state: service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) {
				r.PairsWith, r.SimilarTo = []uuid.UUID{jeans.ID, uuid.Must(uuid.NewV7())}, []uuid.UUID{oxford.ID}
			})},
			contains: []string{"Works with", "Similar to", `href="/items/` + jeans.ID.String() + `"`, `href="/items/` + oxford.ID.String() + `"`, `alt="Jeans"`},
		},
		{
			name: "notes",
			state: service.BuyCheckState{Latest: result(func(r *service.BuyCheckResult) {
				r.Notes = []string{"Runs small"}
			})},
			contains: []string{"Runs small"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, pages.BuyCheckPanel(pages.BuyCheckPanelInput{Want: want, State: tt.state, Items: items}).Render(t.Context(), &buf))
			for _, s := range tt.contains {
				require.Contains(t, buf.String(), s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitWishlistCardBuyCheckButton(t *testing.T) {
	link := []service.WantLink{{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/shirt"}}
	for _, tt := range []struct {
		name  string
		want  service.Want
		shown bool
	}{
		{name: "product with link", want: service.Want{Kind: service.WantProduct, Name: "Shirt", Links: link}, shown: true},
		{name: "style want", want: service.Want{Kind: service.WantStyle, Name: "Shirt", Links: link}},
		{name: "product without links", want: service.Want{Kind: service.WantProduct, Name: "Shirt"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.ID = uuid.Must(uuid.NewV7())
			var buf bytes.Buffer
			require.NoError(t, pages.WishlistCard(pages.WishlistCardInput{Want: tt.want}).Render(t.Context(), &buf))
			require.Equal(t, tt.shown, bytes.Contains(buf.Bytes(), []byte("Should I buy this?")))
		})
	}
}
