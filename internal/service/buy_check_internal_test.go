package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service/ai"
)

func TestUnitChooseLink(t *testing.T) {
	t.Parallel()

	first := WantLink{ID: uuid.Must(uuid.NewV7()), URL: "https://a.example"}
	cheap := WantLink{ID: uuid.Must(uuid.NewV7()), URL: "https://b.example", Price: &Money{Minor: 1500, Currency: "GBP"}}
	dear := WantLink{ID: uuid.Must(uuid.NewV7()), URL: "https://c.example", Price: &Money{Minor: 4000, Currency: "GBP"}}

	tests := []struct {
		name   string
		links  []WantLink
		want   WantLink
		wantOK bool
	}{
		{name: "cheapest priced wins", links: []WantLink{first, dear, cheap}, want: cheap, wantOK: true},
		{name: "first when none priced", links: []WantLink{first, {URL: "https://z.example"}}, want: first, wantOK: true},
		{name: "none", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := chooseLink(tt.links)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitBuildPurchaseInput(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *Money { return &Money{Minor: minor, Currency: "GBP"} }
	tee := Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops", Color: "White", WearCount: 10, Price: gbp(2000)}
	shirt := Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford", Category: "Tops", Color: "Blue", Brand: "J.Crew", WearCount: 6}
	oldTop := Item{ID: uuid.Must(uuid.NewV7()), Name: "Old Top", Category: "Tops", WearCount: 100, Archived: true}
	jeans := Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms", Color: "Navy", WearCount: 2}
	link := WantLink{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/p", Price: gbp(4000)}
	size := Size{System: SizeLetter, Value: "M"}

	tests := []struct {
		name         string
		facts        buyFacts
		wantWears    float64
		wantCPW      *Money
		wantPrice    string
		wantSame     []string
		wantPairable int
	}{
		{
			name: "same-category mean ignores archived",
			facts: buyFacts{
				Want: Want{ID: uuid.Must(uuid.NewV7()), Category: "Tops", Size: &size}, Link: link,
				Product: ProductDetails{Title: "Shirt", Price: gbp(4000)},
				Items:   []Item{tee, shirt, oldTop, jeans},
			},
			wantWears: 8, wantCPW: gbp(500), wantPrice: "40.00 GBP",
			wantSame: []string{tee.ID.String(), shirt.ID.String()}, wantPairable: 1,
		},
		{
			name: "falls back to wardrobe mean",
			facts: buyFacts{
				Want: Want{Category: "Shoes"}, Product: ProductDetails{Price: gbp(3000)},
				Items: []Item{tee, shirt, jeans},
			},
			wantWears: 6, wantCPW: gbp(500), wantPrice: "30.00 GBP", wantPairable: 3,
		},
		{
			name:      "empty wardrobe expects one wear",
			facts:     buyFacts{Want: Want{Category: "Tops"}, Product: ProductDetails{Price: gbp(3000)}},
			wantWears: 1, wantCPW: gbp(3000), wantPrice: "30.00 GBP",
		},
		{
			name:      "no price skips cost per wear",
			facts:     buyFacts{Want: Want{Category: "Tops"}, Items: []Item{tee}},
			wantWears: 10,
			wantSame:  []string{tee.ID.String()},
		},
		{
			name:      "scraped price used over link price",
			facts:     buyFacts{Want: Want{Category: "Tops"}, Link: link, Product: ProductDetails{Price: gbp(1000)}, Items: []Item{tee}},
			wantWears: 10, wantCPW: gbp(100), wantPrice: "10.00 GBP",
			wantSame: []string{tee.ID.String()},
		},
		{
			name:      "link price used when page has none",
			facts:     buyFacts{Want: Want{Category: "Tops"}, Link: link, Items: []Item{tee}},
			wantWears: 10, wantCPW: gbp(400), wantPrice: "40.00 GBP",
			wantSame: []string{tee.ID.String()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in, base := buildPurchaseInput(tt.facts)

			assert.InDelta(t, tt.wantWears, base.ExpectedWears, 0.001)
			assert.Equal(t, tt.wantCPW, base.CostPerWear)
			assert.Equal(t, tt.wantPrice, in.Product.Price)
			var same []string
			for _, s := range in.SameCategory {
				same = append(same, s.ID)
			}
			assert.Equal(t, tt.wantSame, same)
			assert.Len(t, in.Pairable, tt.wantPairable)
			for _, p := range in.Pairable {
				assert.NotEqual(t, oldTop.ID.String(), p.ID)
			}
			assert.Equal(t, tt.facts.Link.ID, base.Checked.LinkID)
			assert.Equal(t, tt.facts.Want.Category, base.Checked.Category)
		})
	}
}

func TestUnitPurchaseItems(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *Money { return &Money{Minor: minor, Currency: "GBP"} }

	tests := []struct {
		name string
		item Item
		want string
	}{
		{name: "price only", item: Item{Name: "Tee", WearCount: 10, Price: gbp(2000)}, want: "2.00 GBP"},
		{name: "repairs raise the net per wear", item: Item{Name: "Boots", WearCount: 10, Price: gbp(8000), RepairCosts: []RepairCost{{Total: Money{Minor: 2500, Currency: "GBP"}, Repairs: 1}}}, want: "10.50 GBP"},
		{name: "a profit clamps at zero", item: Item{Name: "Coat", WearCount: 4, Price: gbp(3000), Archive: ArchiveDetails{Destination: "sold", Amount: gbp(4500)}}, want: "0.00 GBP"},
		{name: "never worn has none", item: Item{Name: "New", Price: gbp(3000)}},
		{name: "no price has none", item: Item{Name: "Gift", WearCount: 3}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := purchaseItems([]Item{tt.item}, 1)

			assert.Equal(t, tt.want, got[0].CostPerWear)
		})
	}
}

func TestUnitBuildPurchaseInputCapsPairable(t *testing.T) {
	t.Parallel()

	items := make([]Item, 50)
	for i := range items {
		items[i] = Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Item %d", i), Category: "Bottoms", WearCount: i}
	}
	in, _ := buildPurchaseInput(buyFacts{Want: Want{Category: "Tops"}, Items: items})
	assert.Len(t, in.Pairable, maxBuyPairable)
	assert.Equal(t, "Item 49", in.Pairable[0].Name, "most worn first")
}

func TestUnitBuildPurchaseInputNewOutfits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		outfits   *WantOutfits
		wantKnown bool
		wantN     *int
		wantUpper bool
	}{
		{name: "not a core want"},
		{name: "exact count", outfits: &WantOutfits{NewOutfits: 7}, wantKnown: true, wantN: new(7)},
		{name: "upper bound", outfits: &WantOutfits{NewOutfits: 3, UpperBound: true}, wantKnown: true, wantN: new(3), wantUpper: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in, base := buildPurchaseInput(buyFacts{Want: Want{Category: "Bottoms"}, Outfits: tt.outfits})

			assert.Equal(t, tt.wantKnown, in.NewOutfitsKnown)
			assert.Equal(t, tt.wantUpper, in.NewOutfitsUpperBound)
			assert.Equal(t, tt.wantN, base.NewOutfits)
			assert.Equal(t, tt.wantUpper, base.UpperBound)
		})
	}
}

func TestUnitBuildPurchaseInputSizes(t *testing.T) {
	t.Parallel()

	in, _ := buildPurchaseInput(buyFacts{
		Want:         Want{Category: "Tops", Brand: "Uniqlo"},
		Chart:        "S | 88\nM | 96",
		Measurements: []Measurement{{Kind: MeasureChest, Value: 1000}, {Kind: MeasureWeight, Value: 72500}},
		Mine:         []MySize{{Category: "Tops", Brand: "Uniqlo", Size: Size{System: SizeLetter, Value: "M"}}},
		Hints:        []SizeHint{{Text: "Your Uniqlo tops run small"}},
	})

	assert.Equal(t, []string{"Chest: 100 cm", "Weight: 72.5 kg"}, in.Measurements)
	assert.Equal(t, []string{"Tops, Uniqlo: M"}, in.MySizes)
	assert.Equal(t, []string{"Your Uniqlo tops run small"}, in.SizeHints)
	assert.Equal(t, "S | 88\nM | 96", in.Product.SizeChart)
}

func TestUnitSanitizeBuyCheck(t *testing.T) {
	t.Parallel()

	known := uuid.Must(uuid.NewV7())
	ids := make([]uuid.UUID, 6)
	known6 := map[uuid.UUID]bool{}
	strs := make([]string, 6)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7())
		known6[ids[i]] = true
		strs[i] = ids[i].String()
	}
	notes := []string{"a", "b", "c", "d"}

	tests := []struct {
		name string
		in   sanitizeInput
		want BuyCheckResult
	}{
		{
			name: "valid result passes through",
			in: sanitizeInput{
				Raw: ai.PurchaseVerdict{
					Verdict: "buy", Reason: "Fills a gap",
					Size:      ai.PurchaseSize{Value: "M", System: "letter", Confidence: "high", Why: "Chest 100 is M"},
					PairsWith: []string{known.String()},
				},
				Base:     BuyCheckResult{ChartFound: true},
				KnownIDs: map[uuid.UUID]bool{known: true}, HasSizeData: true,
			},
			want: BuyCheckResult{
				Verdict: BuyVerdictBuy, Reason: "Fills a gap", Size: "M", SizeConfidence: SizeConfidenceHigh, SizeWhy: "Chest 100 is M",
				PairsWith: []uuid.UUID{known}, ChartFound: true,
			},
		},
		{
			name: "unknown verdict becomes maybe",
			in:   sanitizeInput{Raw: ai.PurchaseVerdict{Verdict: "BUY!", Size: ai.PurchaseSize{Confidence: "certain", Value: "M"}}, Base: BuyCheckResult{ChartFound: true}, HasSizeData: true},
			want: BuyCheckResult{Verdict: BuyVerdictMaybe, Size: "M", SizeConfidence: SizeConfidenceLow, ChartFound: true},
		},
		{
			name: "verdict case and spaces are tolerated",
			in:   sanitizeInput{Raw: ai.PurchaseVerdict{Verdict: " Skip "}, HasSizeData: true},
			want: BuyCheckResult{Verdict: BuyVerdictSkip, SizeConfidence: SizeConfidenceNone},
		},
		{
			name: "unknown and malformed ids dropped, lists capped",
			in: sanitizeInput{
				Raw: ai.PurchaseVerdict{
					Verdict:   "maybe",
					PairsWith: append([]string{"nope", uuid.Must(uuid.NewV7()).String()}, strs...),
					SimilarTo: append(strs, strs[0]),
					Notes:     notes,
				},
				KnownIDs: known6, HasSizeData: true,
			},
			want: BuyCheckResult{
				Verdict: BuyVerdictMaybe, SizeConfidence: SizeConfidenceNone,
				PairsWith: ids[:maxBuyPairs], SimilarTo: ids[:maxBuySimilar], Notes: notes[:maxBuyNotes],
			},
		},
		{
			name: "high confidence without a chart is lowered",
			in: sanitizeInput{
				Raw:         ai.PurchaseVerdict{Verdict: "buy", Size: ai.PurchaseSize{Value: "L", Confidence: "high", Why: "Usually L"}},
				HasSizeData: true,
			},
			want: BuyCheckResult{Verdict: BuyVerdictBuy, Size: "L", SizeConfidence: SizeConfidenceLow, SizeWhy: "Usually L"},
		},
		{
			name: "no size data never guesses",
			in: sanitizeInput{
				Raw:  ai.PurchaseVerdict{Verdict: "buy", Size: ai.PurchaseSize{Value: "M", Confidence: "high", Why: "Looks like M"}},
				Base: BuyCheckResult{ChartFound: true},
			},
			want: BuyCheckResult{Verdict: BuyVerdictBuy, SizeConfidence: SizeConfidenceNone, NeedsSizes: true, ChartFound: true},
		},
		{
			name: "empty size value means none",
			in:   sanitizeInput{Raw: ai.PurchaseVerdict{Verdict: "maybe", Size: ai.PurchaseSize{Confidence: "high"}}, Base: BuyCheckResult{ChartFound: true}, HasSizeData: true},
			want: BuyCheckResult{Verdict: BuyVerdictMaybe, SizeConfidence: SizeConfidenceNone, ChartFound: true},
		},
		{
			name: "reason is trimmed and capped",
			in:   sanitizeInput{Raw: ai.PurchaseVerdict{Verdict: "maybe", Reason: "  " + strings.Repeat("x", 400) + "  "}, HasSizeData: true},
			want: BuyCheckResult{Verdict: BuyVerdictMaybe, Reason: strings.Repeat("x", maxBuyReason), SizeConfidence: SizeConfidenceNone},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, sanitizeBuyCheck(tt.in))
		})
	}
}

func TestUnitHasSizeData(t *testing.T) {
	letterM := MySize{Category: "Tops", Size: Size{System: SizeLetter, Value: "M"}}
	chest40 := MySize{Category: "Tops", Size: Size{System: SizeChest, Value: "40"}}
	for _, tt := range []struct {
		name  string
		facts buyFacts
		want  bool
	}{
		{name: "nothing", facts: buyFacts{Want: Want{Category: "Tops"}}},
		{name: "measurements", facts: buyFacts{Measurements: []Measurement{{}}}, want: true},
		{name: "one usual size", facts: buyFacts{Want: Want{Category: "Tops"}, Mine: []MySize{letterM}}, want: true},
		{name: "two size systems", facts: buyFacts{Want: Want{Category: "Tops"}, Mine: []MySize{letterM, chest40}}, want: true},
		{name: "other category only", facts: buyFacts{Want: Want{Category: "Shoes"}, Mine: []MySize{letterM}}},
		{name: "category from product", facts: buyFacts{Product: ProductDetails{Category: "Tops"}, Mine: []MySize{letterM, chest40}}, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, hasSizeData(tt.facts))
		})
	}
}
