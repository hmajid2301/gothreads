package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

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
	NewOutfits     *int            `json:"new_outfits,omitempty"`
	UpperBound     bool            `json:"new_outfits_upper_bound,omitempty"`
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
	Outfits      *WantOutfits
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
	if f.Outfits != nil {
		n := f.Outfits.NewOutfits
		base.NewOutfits, base.UpperBound = &n, f.Outfits.UpperBound
		in.NewOutfits, in.NewOutfitsUpperBound, in.NewOutfitsKnown = n, f.Outfits.UpperBound, true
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
		if net, ok := ItemNetCost(item); ok {
			if perWear, ok := net.PerWear(item.WearCount); ok {
				p.CostPerWear = formatMoney(perWear)
			}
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

const (
	BuyCheckJobKind       = "wishlist.buy_check"
	buyCheckResourceType  = "want"
	buyCheckFailedMessage = "AI couldn't check this right now. Try again in a moment."
	buyCheckStuckAfter    = 5 * time.Minute
)

var ErrWantNoLink = errors.New("want has no link")

type PurchaseChecker interface {
	CheckPurchase(ctx context.Context, in ai.PurchaseInput) (ai.PurchaseVerdict, error)
	ComparePurchasePhotos(ctx context.Context, in ai.PurchasePhotoInput) ([]string, error)
}

type WantOutfitCounter interface {
	WantNewOutfits(ctx context.Context, want Want) (WantOutfits, bool, error)
}

type BuySizes interface {
	Page(ctx context.Context) (SizesPage, error)
}

type BuyCheckJobStore interface {
	jobLifecycleStore
	ListBuyCheckJobs(ctx context.Context, wantIDs []uuid.UUID) ([]BuyCheckJob, error)
}

type BuyCheckJob struct {
	WantID uuid.UUID
	Job    JobSnapshot
}

type EnqueueBuyCheckInput struct {
	Job    CreateJobInput
	WantID uuid.UUID
}

type BuyCheckDispatcher interface {
	EnqueueBuyCheck(ctx context.Context, input EnqueueBuyCheckInput) (JobSnapshot, error)
}

type BuyCheckWishlist interface {
	GetWant(ctx context.Context, id uuid.UUID) (Want, error)
	FillFromProduct(ctx context.Context, want Want, details ProductDetails)
}

type BuyCheckServiceInput struct {
	Photos        aiImageReader
	ProductImages WishlistImageReader
	LinkPreviews  interface {
		GetWantLinkImage(context.Context, WantLinkKey) (WantLinkImage, error)
	}
	Wishlist   BuyCheckWishlist
	Chart      SizeChartFinder
	Items      ItemLister
	Costs      RepairCostAttacher
	Sizes      BuySizes
	AI         PurchaseChecker
	Jobs       BuyCheckJobStore
	Dispatcher BuyCheckDispatcher
	Outfits    WantOutfitCounter
}

type BuyCheckService struct {
	photos        aiImageReader
	productImages WishlistImageReader
	linkPreviews  interface {
		GetWantLinkImage(context.Context, WantLinkKey) (WantLinkImage, error)
	}
	wishlist   BuyCheckWishlist
	chart      SizeChartFinder
	items      ItemLister
	costs      RepairCostAttacher
	sizes      BuySizes
	ai         PurchaseChecker
	jobs       BuyCheckJobStore
	dispatcher BuyCheckDispatcher
	outfits    WantOutfitCounter
	lookAlikes ProductLookAlikes
}

func NewBuyCheckService(in BuyCheckServiceInput) *BuyCheckService {
	return &BuyCheckService{
		photos: in.Photos, productImages: in.ProductImages, linkPreviews: in.LinkPreviews,
		wishlist: in.Wishlist, chart: in.Chart, items: in.Items, costs: in.Costs, sizes: in.Sizes,
		ai: in.AI, jobs: in.Jobs, dispatcher: in.Dispatcher, outfits: in.Outfits,
	}
}

type BuyCheckState struct {
	Latest    *BuyCheckResult
	LatestAt  time.Time
	JobID     uuid.UUID
	StartedAt time.Time
	Running   bool
	Failed    string
	Stale     bool
}

type buyCheckPayload struct {
	WantID uuid.UUID `json:"want_id"`
}

func (s *BuyCheckService) Enqueue(ctx context.Context, userID, wantID uuid.UUID) error {
	want, err := s.wishlist.GetWant(ctx, wantID)
	if err != nil {
		return fmt.Errorf("failed to get want: %w", err)
	}
	if _, ok := chooseLink(want.Links); !ok {
		return ErrWantNoLink
	}
	states, err := s.States(ctx, []Want{want})
	if err != nil {
		return err
	}
	if states[wantID].Running {
		return nil
	}
	payload, err := json.Marshal(buyCheckPayload{WantID: wantID})
	if err != nil {
		return fmt.Errorf("failed to marshal buy check payload: %w", err)
	}
	if _, err := s.dispatcher.EnqueueBuyCheck(ctx, EnqueueBuyCheckInput{
		Job:    CreateJobInput{UserID: userID, Label: want.Name, Payload: payload},
		WantID: wantID,
	}); err != nil {
		return fmt.Errorf("failed to enqueue buy check: %w", err)
	}
	return nil
}

func (s *BuyCheckService) States(ctx context.Context, wants []Want) (map[uuid.UUID]BuyCheckState, error) {
	out := make(map[uuid.UUID]BuyCheckState, len(wants))
	if len(wants) == 0 {
		return out, nil
	}
	byID := make(map[uuid.UUID]Want, len(wants))
	ids := make([]uuid.UUID, 0, len(wants))
	for _, w := range wants {
		byID[w.ID] = w
		ids = append(ids, w.ID)
	}
	rows, err := s.jobs.ListBuyCheckJobs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list buy checks: %w", err)
	}
	slices.SortStableFunc(rows, func(a, b BuyCheckJob) int { return a.Job.CreatedAt.Compare(b.Job.CreatedAt) })
	for _, row := range rows {
		state := out[row.WantID]
		state.JobID, state.StartedAt = uuid.Nil, time.Time{}
		switch row.Job.Status {
		case JobStatusCompleted:
			var result BuyCheckResult
			if err := json.Unmarshal(row.Job.Result, &result); err != nil {
				return nil, fmt.Errorf("failed to decode buy check: %w", err)
			}
			state.Latest, state.LatestAt = &result, row.Job.UpdatedAt
			state.Running, state.Failed = false, ""
		case JobStatusFailed:
			state.Running, state.Failed = false, row.Job.ErrorMessage
		case JobStatusCancelled:
			state.Running, state.Failed = false, ""
		default:
			if time.Since(row.Job.CreatedAt) > buyCheckStuckAfter {
				state.Running, state.Failed = false, buyCheckFailedMessage
			} else {
				state.Running, state.Failed = true, ""
				state.JobID, state.StartedAt = row.Job.ID, row.Job.CreatedAt
			}
		}
		out[row.WantID] = state
	}
	for id, state := range out {
		if state.Latest != nil {
			if link, ok := chooseLink(byID[id].Links); ok {
				state.Stale = state.Latest.Checked != subjectFor(byID[id], link)
			} else {
				state.Stale = true
			}
			out[id] = state
		}
	}
	return out, nil
}

func (s *BuyCheckService) Process(ctx context.Context, jobID, wantID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) || aiJobCancelled(ctx, err) {
			return aiJobCancellationResult(err)
		}
		return fmt.Errorf("failed to mark buy check processing: %w", err)
	}
	defer func() {
		if aiJobCancelled(ctx, err) {
			err = aiJobCancellationResult(err)
			return
		}
		if err != nil {
			statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if _, failedErr := workflow.markFailed(statusCtx, jobID, buyCheckFailedMessage); aiJobCancelled(ctx, failedErr) {
				err = aiJobCancellationResult(failedErr)
			}
		}
	}()

	result, err := s.check(ctx, wantID)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("failed to marshal buy check: %w", err)
	}
	if err := workflow.markCompleted(ctx, jobID, encoded, buyCheckResourceType, wantID); err != nil {
		return fmt.Errorf("failed to mark buy check completed: %w", err)
	}
	return nil
}

func (s *BuyCheckService) check(ctx context.Context, wantID uuid.UUID) (BuyCheckResult, error) {
	want, err := s.wishlist.GetWant(ctx, wantID)
	if err != nil {
		return BuyCheckResult{}, fmt.Errorf("failed to get want: %w", err)
	}
	link, ok := chooseLink(want.Links)
	if !ok {
		return BuyCheckResult{}, ErrWantNoLink
	}
	page, chart, err := s.chart.FindSizeChart(ctx, link.URL)
	if err != nil {
		return BuyCheckResult{}, fmt.Errorf("failed to read product page: %w", err)
	}
	s.wishlist.FillFromProduct(ctx, want, page.Details)
	if refreshed, err := s.wishlist.GetWant(ctx, wantID); err == nil {
		want = refreshed
	}
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return BuyCheckResult{}, fmt.Errorf("failed to list items: %w", err)
	}
	if s.costs != nil {
		if items, err = s.costs.AttachRepairCosts(ctx, items); err != nil {
			return BuyCheckResult{}, fmt.Errorf("failed to attach repair costs: %w", err)
		}
	}
	sizes, err := s.sizes.Page(ctx)
	if err != nil {
		return BuyCheckResult{}, fmt.Errorf("failed to load sizes: %w", err)
	}

	facts := buyFacts{
		Want: want, Link: link, Product: page.Details, Chart: chart, Items: items,
		Mine: sizes.MySizes, Measurements: sizes.Measurements, Hints: sizes.Hints,
		Outfits: s.wantOutfits(ctx, want),
	}
	input, base := buildPurchaseInput(facts)
	raw, err := s.ai.CheckPurchase(ctx, input)
	if err != nil {
		return BuyCheckResult{}, fmt.Errorf("failed to check purchase: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return BuyCheckResult{}, err
	}
	known := make(map[uuid.UUID]bool, len(items))
	for _, item := range items {
		if !item.Archived {
			known[item.ID] = true
		}
	}
	result := sanitizeBuyCheck(sanitizeInput{Raw: raw, Base: base, KnownIDs: known, HasSizeData: hasSizeData(facts)})
	if similar, ok := s.embeddingSimilarity(ctx, facts); ok {
		result.SimilarTo = similar
	} else if similar, ok := s.comparePhotoSimilarity(ctx, purchasePhotoFacts{Facts: facts, Input: input}); ok {
		result.SimilarTo = similar
	}
	return result, nil
}

func (s *BuyCheckService) wantOutfits(ctx context.Context, want Want) *WantOutfits {
	if s.outfits == nil {
		return nil
	}
	outfits, ok, err := s.outfits.WantNewOutfits(ctx, want)
	if err != nil || !ok {
		return nil
	}
	return &outfits
}

func hasSizeData(f buyFacts) bool {
	if len(f.Measurements) > 0 {
		return true
	}
	category := cmp.Or(f.Want.Category, f.Product.Category)
	if category == "" {
		return false
	}
	brand, general := matchingSizes(f.Mine, UsualSizeQuery{Category: category, Brand: cmp.Or(f.Want.Brand, f.Product.Brand)})
	return len(brand)+len(general) > 0
}
