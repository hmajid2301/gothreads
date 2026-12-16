package service

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

type BuyVerdict string

const (
	BuyVerdictBuy   BuyVerdict = "buy"
	BuyVerdictMaybe BuyVerdict = "maybe"
	BuyVerdictSkip  BuyVerdict = "skip"
)

type SizeConfidence string

const (
	SizeConfidenceHigh SizeConfidence = "high"
	SizeConfidenceLow  SizeConfidence = "low"
	SizeConfidenceNone SizeConfidence = "none"
)

const (
	maxBuyPairable   = 30
	maxBuySameItems  = 25
	maxBuyPairs      = 4
	maxBuySimilar    = 3
	maxBuyNotes      = 3
	maxBuyReason     = 280
	maxBuyNote       = 160
	maxTopCategories = 3
)

type BuyCheckSubject struct {
	LinkID   uuid.UUID `json:"link_id"`
	URL      string    `json:"url"`
	Category string    `json:"category"`
	Size     string    `json:"size"`
}

type BuyCheckResult struct {
	Verdict        BuyVerdict      `json:"verdict"`
	Reason         string          `json:"reason"`
	Size           string          `json:"size"`
	SizeConfidence SizeConfidence  `json:"size_confidence"`
	SizeWhy        string          `json:"size_why"`
	NeedsSizes     bool            `json:"needs_sizes"`
	PairsWith      []uuid.UUID     `json:"pairs_with"`
	SimilarTo      []uuid.UUID     `json:"similar_to"`
	CostPerWear    *Money          `json:"cost_per_wear"`
	ExpectedWears  float64         `json:"expected_wears"`
	Notes          []string        `json:"notes"`
	ChartFound     bool            `json:"chart_found"`
	Checked        BuyCheckSubject `json:"checked"`
}

type buyFacts struct {
	Want         Want
	Link         WantLink
	Product      ProductDetails
	Chart        string
	Items        []Item
	Mine         []MySize
	Measurements []Measurement
	Hints        []SizeHint
}

type sanitizeInput struct {
	Raw         ai.PurchaseVerdict
	Base        BuyCheckResult
	KnownIDs    map[uuid.UUID]bool
	HasSizeData bool
}

func chooseLink(links []WantLink) (WantLink, bool) {
	if len(links) == 0 {
		return WantLink{}, false
	}
	best, found := WantLink{}, false
	for _, l := range links {
		if l.Price != nil && (!found || l.Price.Minor < best.Price.Minor) {
			best, found = l, true
		}
	}
	if found {
		return best, true
	}
	return links[0], true
}

func subjectFor(want Want, link WantLink) BuyCheckSubject {
	s := BuyCheckSubject{LinkID: link.ID, URL: link.URL, Category: want.Category}
	if want.Size != nil {
		s.Size = want.Size.Key()
	}
	return s
}

func buildPurchaseInput(f buyFacts) (ai.PurchaseInput, BuyCheckResult) {
	owned := make([]Item, 0, len(f.Items))
	for _, item := range f.Items {
		if !item.Archived {
			owned = append(owned, item)
		}
	}

	var same []Item
	for _, item := range owned {
		if f.Want.Category != "" && item.Category == f.Want.Category {
			same = append(same, item)
		}
	}
	categoryAvg, wardrobeAvg := meanWears(same), meanWears(owned)
	expected := categoryAvg
	if len(same) == 0 {
		expected = wardrobeAvg
	}
	expected = max(expected, 1)

	price := f.Product.Price
	if price == nil {
		price = f.Link.Price
	}
	base := BuyCheckResult{ExpectedWears: expected, ChartFound: strings.TrimSpace(f.Chart) != "", Checked: subjectFor(f.Want, f.Link)}
	money := ai.PurchaseMoney{ExpectedWears: expected, CategoryAvgWears: categoryAvg, WardrobeAvgWears: wardrobeAvg}
	var priceText string
	if price != nil {
		cpw := Money{Minor: int64(float64(price.Minor)/expected + 0.5), Currency: price.Currency}
		base.CostPerWear = &cpw
		money.CostPerWear = formatMoney(cpw)
		priceText = formatMoney(*price)
	}

	in := ai.PurchaseInput{
		Product: ai.PurchaseProduct{
			Title:       f.Product.Title,
			Brand:       cmp.Or(f.Product.Brand, f.Want.Brand),
			Category:    cmp.Or(f.Want.Category, f.Product.Category),
			Price:       priceText,
			Materials:   FormatMaterials(f.Product.Materials),
			Description: f.Product.Description,
			SizeChart:   f.Chart,
		},
		Money:         money,
		SameCategory:  purchaseItems(sortByWears(same), maxBuySameItems),
		Pairable:      purchaseItems(sortByWears(otherCategories(owned, f.Want.Category)), maxBuyPairable),
		TopCategories: topCategories(owned),
	}
	for _, m := range f.Measurements {
		in.Measurements = append(in.Measurements, fmt.Sprintf("%s: %s", m.Kind.Label(), FormatMeasurement(m.Kind, m.Value, UnitsMetric)))
	}
	for _, s := range f.Mine {
		label := s.Category
		if s.Brand != "" {
			label = fmt.Sprintf("%s, %s", label, s.Brand)
		}
		in.MySizes = append(in.MySizes, fmt.Sprintf("%s: %s", label, s.Size.String()))
	}
	for _, h := range f.Hints {
		in.SizeHints = append(in.SizeHints, h.Text)
	}
	return in, base
}

func otherCategories(items []Item, category string) []Item {
	if category == "" {
		return items
	}
	out := make([]Item, 0, len(items))
	for _, item := range items {
		if item.Category != category {
			out = append(out, item)
		}
	}
	return out
}

func sortByWears(items []Item) []Item {
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b Item) int { return cmp.Compare(b.WearCount, a.WearCount) })
	return sorted
}

func purchaseItems(items []Item, limit int) []ai.PurchaseItem {
	out := make([]ai.PurchaseItem, 0, min(len(items), limit))
	for _, item := range items {
		if len(out) == limit {
			break
		}
		p := ai.PurchaseItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, Colour: item.Color, Brand: item.Brand, Wears: item.WearCount}
		if item.Price != nil && item.WearCount > 0 {
			p.CostPerWear = formatMoney(item.Price.PerWear(item.WearCount))
		}
		out = append(out, p)
	}
	return out
}

func meanWears(items []Item) float64 {
	if len(items) == 0 {
		return 0
	}
	total := 0
	for _, item := range items {
		total += item.WearCount
	}
	return float64(total) / float64(len(items))
}

func topCategories(items []Item) []string {
	wears := map[string]int{}
	for _, item := range items {
		wears[item.Category] += item.WearCount
	}
	cats := make([]string, 0, len(wears))
	for c := range wears {
		cats = append(cats, c)
	}
	slices.SortFunc(cats, func(a, b string) int { return cmp.Or(cmp.Compare(wears[b], wears[a]), cmp.Compare(a, b)) })
	return cats[:min(len(cats), maxTopCategories)]
}

func formatMoney(m Money) string {
	return fmt.Sprintf("%s %s", m.Decimal(), m.Currency)
}

func sanitizeBuyCheck(in sanitizeInput) BuyCheckResult {
	r := in.Base
	r.Verdict = BuyVerdictMaybe
	switch v := BuyVerdict(strings.ToLower(strings.TrimSpace(in.Raw.Verdict))); v {
	case BuyVerdictBuy, BuyVerdictMaybe, BuyVerdictSkip:
		r.Verdict = v
	}
	r.Reason = truncateRunes(strings.TrimSpace(in.Raw.Reason), maxBuyReason)
	r.PairsWith = knownIDs(in.Raw.PairsWith, in.KnownIDs, maxBuyPairs)
	r.SimilarTo = knownIDs(in.Raw.SimilarTo, in.KnownIDs, maxBuySimilar)
	r.Notes = nil
	for _, n := range in.Raw.Notes {
		if n = strings.TrimSpace(n); n != "" && len(r.Notes) < maxBuyNotes {
			r.Notes = append(r.Notes, truncateRunes(n, maxBuyNote))
		}
	}

	r.Size, r.SizeWhy = strings.TrimSpace(in.Raw.Size.Value), strings.TrimSpace(in.Raw.Size.Why)
	switch c := SizeConfidence(strings.ToLower(strings.TrimSpace(in.Raw.Size.Confidence))); {
	case !in.HasSizeData:
		r.Size, r.SizeWhy, r.SizeConfidence, r.NeedsSizes = "", "", SizeConfidenceNone, true
	case r.Size == "":
		r.SizeWhy, r.SizeConfidence = "", SizeConfidenceNone
	case c == SizeConfidenceHigh && r.ChartFound:
		r.SizeConfidence = SizeConfidenceHigh
	default:
		r.SizeConfidence = SizeConfidenceLow
	}
	return r
}

func knownIDs(raw []string, known map[uuid.UUID]bool, limit int) []uuid.UUID {
	var out []uuid.UUID
	for _, s := range raw {
		id, err := uuid.FromString(strings.TrimSpace(s))
		if err != nil || !known[id] || slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
		if len(out) == limit {
			break
		}
	}
	return out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
