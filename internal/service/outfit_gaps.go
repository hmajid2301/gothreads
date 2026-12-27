package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/formality"
	"gothreads/internal/service/outfitformula"
)

const (
	OutfitGapsRankJobKind = "outfit_gaps.rank"
	GapsShown             = 5
	GapPairsShown         = 4
	MaxGaps               = 20
	gapsRanked            = 10
	gapRankHistory        = 20
	gapRankFailedMessage  = "AI couldn't rank these right now. Try again in a moment."
	gapCollectionResource = "collection"
)

var ErrInvalidGap = errors.New("invalid gap")

var (
	gapSlotOrder      = []outfitformula.Slot{outfitformula.SlotBottom, outfitformula.SlotTop, outfitformula.SlotShoes, outfitformula.SlotDress}
	gapSlotKeys       = map[outfitformula.Slot]string{outfitformula.SlotTop: "top", outfitformula.SlotBottom: "bottom", outfitformula.SlotDress: "dress", outfitformula.SlotShoes: "shoes"}
	gapSlotNouns      = map[outfitformula.Slot]string{outfitformula.SlotTop: "tops", outfitformula.SlotBottom: "bottoms", outfitformula.SlotDress: "dresses", outfitformula.SlotShoes: "shoes"}
	gapSlotCategories = map[outfitformula.Slot]string{outfitformula.SlotTop: "Tops", outfitformula.SlotBottom: "Bottoms", outfitformula.SlotDress: "Dresses", outfitformula.SlotShoes: "Shoes"}
	neutralSwatches   = []string{"Beige", "Black", "Brown", "Grey", "Navy", "White"}
)

type GapScope struct {
	UserID       uuid.UUID
	CollectionID *uuid.UUID
}

func (s GapScope) resource() (string, uuid.UUID) {
	if s.CollectionID != nil {
		return gapCollectionResource, *s.CollectionID
	}
	return "", uuid.Nil
}

func (s GapScope) owns(job JobSnapshot) bool {
	kind, id := s.resource()
	if kind == "" {
		return !job.HasResource
	}
	return job.HasResource && job.ResourceType == kind && job.ResourceID == id
}

type Gap struct {
	Key        string
	Slot       outfitformula.Slot
	Swatch     string
	Formality  string
	NewOutfits int
	AlsoIn     []string
	Name       string
	Reason     string
	Wanted     bool
	WantedIn   []string
	PairsWith  []uuid.UUID
}

func (g Gap) SlotNoun() string {
	return gapSlotNouns[g.Slot]
}

func (g Gap) Category() string {
	return gapSlotCategories[g.Slot]
}

type GapsResult struct {
	Gaps    []Gap
	Owned   map[uuid.UUID]Item
	Ranking GapRankingState
}

type GapRankingState struct {
	Running  bool
	Failed   string
	Stale    bool
	RankedAt *time.Time
}

type WantOutfits struct {
	NewOutfits int
	UpperBound bool
}

type AddGapInput struct {
	UserID       uuid.UUID
	Key          string
	Swatch       string
	CollectionID *uuid.UUID
}

type AddGapResult struct {
	Want       Want
	NewOutfits int
}

type GapFormula interface {
	Prepare(ctx context.Context, items []Item) (outfitformula.Input, error)
}

type GapWishlist interface {
	ListWants(ctx context.Context) ([]Want, error)
	CreateWant(ctx context.Context, in CreateWantInput) (Want, error)
}

type GapCollections interface {
	ActiveMembers(ctx context.Context, id uuid.UUID) ([]Item, error)
}

type GapRanker interface {
	RankGaps(ctx context.Context, in ai.RankGapsInput) ([]ai.RankedGap, error)
}

type GapJobStore interface {
	jobLifecycleStore
	GetJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error)
}

type EnqueueGapRankingInput struct {
	Job CreateJobInput
}

type GapRankingDispatcher interface {
	EnqueueGapRanking(ctx context.Context, in EnqueueGapRankingInput) (JobSnapshot, error)
}

type OutfitGapsServiceInput struct {
	Items       ItemLister
	Collections GapCollections
	Formula     GapFormula
	Wishlist    GapWishlist
	Ranker      GapRanker
	Jobs        GapJobStore
	Dispatcher  GapRankingDispatcher
	Taste       TastePrompter
	Now         func() time.Time
}

type OutfitGapsService struct {
	items       ItemLister
	collections GapCollections
	formula     GapFormula
	wishlist    GapWishlist
	ranker      GapRanker
	jobs        GapJobStore
	dispatcher  GapRankingDispatcher
	taste       TastePrompter
	now         func() time.Time
}

func NewOutfitGapsService(in OutfitGapsServiceInput) *OutfitGapsService {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	return &OutfitGapsService{
		items: in.Items, collections: in.Collections, formula: in.Formula, wishlist: in.Wishlist, ranker: in.Ranker,
		jobs: in.Jobs, dispatcher: in.Dispatcher, taste: in.Taste, now: now,
	}
}

type gapRankingRow struct {
	Key        string   `json:"key"`
	Slot       string   `json:"slot"`
	Swatch     string   `json:"swatch"`
	Formality  string   `json:"formality"`
	NewOutfits int      `json:"new_outfits"`
	AlsoIn     []string `json:"also_in,omitempty"`
}

type gapRankingPayload struct {
	Gaps         []gapRankingRow `json:"gaps"`
	CollectionID *uuid.UUID      `json:"collection_id,omitempty"`
}

type gapRankingResult struct {
	Fingerprint string         `json:"fingerprint"`
	Ranked      []ai.RankedGap `json:"ranked"`
}

func (s *OutfitGapsService) Gaps(ctx context.Context, scope GapScope) (GapsResult, error) {
	rows, items, err := s.scoredGaps(ctx, scope)
	if err != nil {
		return GapsResult{}, err
	}
	latest, completed, err := s.rankingJobs(ctx, scope)
	if err != nil {
		return GapsResult{}, err
	}
	state := rankingState(latest, s.now())
	if completed != nil {
		saved, err := decodeGapRanking(*completed)
		if err != nil {
			return GapsResult{}, err
		}
		rows, state.Stale = applyGapRanking(rows, saved)
		rankedAt := completed.UpdatedAt
		state.RankedAt = &rankedAt
	}
	return GapsResult{Gaps: rows, Owned: shownPairs(rows, items), Ranking: state}, nil
}

func (s *OutfitGapsService) ruleGaps(ctx context.Context, scope GapScope) ([]Gap, error) {
	rows, _, err := s.scoredGaps(ctx, scope)
	return rows, err
}

func (s *OutfitGapsService) scoredGaps(ctx context.Context, scope GapScope) ([]Gap, []Item, error) {
	items, err := s.scopeItems(ctx, scope)
	if err != nil {
		return nil, nil, err
	}
	in, err := s.formula.Prepare(ctx, items)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to prepare outfit formula: %w", err)
	}
	rows := groupGaps(scoreGaps(in))
	wants, err := s.wishlist.ListWants(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list wants: %w", err)
	}
	markWanted(rows, wants)
	addPairs(rows, in, items)
	return rows, items, nil
}

func addPairs(rows []Gap, in outfitformula.Input, items []Item) {
	byID := make(map[uuid.UUID]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	for i := range rows {
		row := &rows[i]
		row.PairsWith = outfitformula.Partners(in, outfitformula.Piece{Slot: row.Slot, Swatch: row.Swatch, Formality: row.Formality})
		slices.SortStableFunc(row.PairsWith, func(a, b uuid.UUID) int {
			return cmp.Or(cmp.Compare(byID[b].WearCount, byID[a].WearCount), cmp.Compare(byID[a].Name, byID[b].Name))
		})
	}
}

func shownPairs(rows []Gap, items []Item) map[uuid.UUID]Item {
	shown := map[uuid.UUID]bool{}
	for _, row := range rows {
		for _, id := range row.PairsWith[:min(len(row.PairsWith), GapPairsShown)] {
			shown[id] = true
		}
	}
	out := make(map[uuid.UUID]Item, len(shown))
	for _, item := range items {
		if shown[item.ID] {
			out[item.ID] = item
		}
	}
	return out
}

func (s *OutfitGapsService) scopeItems(ctx context.Context, scope GapScope) ([]Item, error) {
	if scope.CollectionID != nil {
		members, err := s.collections.ActiveMembers(ctx, *scope.CollectionID)
		if err != nil {
			return nil, fmt.Errorf("failed to list collection members: %w", err)
		}
		return members, nil
	}
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}
	return items, nil
}

func (s *OutfitGapsService) rankingJobs(ctx context.Context, scope GapScope) (latest, completed *JobSnapshot, err error) {
	rows, err := newJobWorkflow(s.jobs).listRecentByKind(ctx, scope.UserID, OutfitGapsRankJobKind, gapRankHistory)
	if err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		if !scope.owns(row) {
			continue
		}
		if latest == nil {
			latest = &row
		}
		if row.Status == JobStatusCompleted {
			return latest, &row, nil
		}
	}
	return latest, nil, nil
}

func rankingState(latest *JobSnapshot, now time.Time) GapRankingState {
	var state GapRankingState
	if latest == nil {
		return state
	}
	switch latest.Status {
	case JobStatusCompleted:
	case JobStatusFailed:
		state.Failed = cmp.Or(latest.ErrorMessage, gapRankFailedMessage)
	default:
		if now.Sub(latest.CreatedAt) > buyCheckStuckAfter {
			state.Failed = gapRankFailedMessage
		} else {
			state.Running = true
		}
	}
	return state
}

func decodeGapRanking(job JobSnapshot) (gapRankingResult, error) {
	var saved gapRankingResult
	if err := json.Unmarshal(job.Result, &saved); err != nil {
		return gapRankingResult{}, fmt.Errorf("failed to decode gap ranking: %w", err)
	}
	return saved, nil
}

func (s *OutfitGapsService) EnqueueRanking(ctx context.Context, scope GapScope) error {
	rows, err := s.ruleGaps(ctx, scope)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	latest, _, err := s.rankingJobs(ctx, scope)
	if err != nil {
		return err
	}
	if rankingState(latest, s.now()).Running {
		return nil
	}
	payload := gapRankingPayload{CollectionID: scope.CollectionID}
	for _, g := range rows[:min(len(rows), gapsRanked)] {
		payload.Gaps = append(payload.Gaps, gapRankingRow{
			Key: g.Key, Slot: g.SlotNoun(), Swatch: g.Swatch, Formality: g.Formality, NewOutfits: g.NewOutfits, AlsoIn: g.AlsoIn,
		})
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal gap ranking payload: %w", err)
	}
	kind, id := scope.resource()
	if _, err := s.dispatcher.EnqueueGapRanking(ctx, EnqueueGapRankingInput{
		Job: CreateJobInput{UserID: scope.UserID, Label: "gaps", Payload: encoded, ResourceType: kind, ResourceID: id},
	}); err != nil {
		return fmt.Errorf("failed to enqueue gap ranking: %w", err)
	}
	return nil
}

var outfitGapsDisclosure = AIDisclosure{
	Sends:   []string{"Candidate gaps and how many outfits they unlock, plus counts of owned pieces by slot, colour and formality.", tasteSends},
	NotSent: []string{"Your item list, photos and body measurements."},
}

func (s *OutfitGapsService) ProcessRanking(ctx context.Context, jobID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark gap ranking processing: %w", err)
	}
	defer func() {
		if err != nil {
			statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			_, _ = workflow.markFailed(statusCtx, jobID, gapRankFailedMessage)
		}
	}()

	userID := identity.GetFromContext(ctx).UserID
	job, err := s.jobs.GetJob(ctx, userID, jobID)
	if err != nil {
		return fmt.Errorf("failed to get gap ranking job: %w", err)
	}
	var payload gapRankingPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("failed to decode gap ranking payload: %w", err)
	}
	scope := GapScope{UserID: userID, CollectionID: payload.CollectionID}
	items, err := s.scopeItems(ctx, scope)
	if err != nil {
		return err
	}
	in, err := s.formula.Prepare(ctx, items)
	if err != nil {
		return fmt.Errorf("failed to prepare outfit formula: %w", err)
	}
	candidates := make([]ai.GapCandidate, len(payload.Gaps))
	given := make([]Gap, len(payload.Gaps))
	for i, row := range payload.Gaps {
		candidates[i] = ai.GapCandidate{Key: row.Key, Slot: row.Slot, Swatch: row.Swatch, Formality: row.Formality, NewOutfits: row.NewOutfits}
		given[i] = Gap{Key: row.Key, NewOutfits: row.NewOutfits}
	}
	ranked, err := s.ranker.RankGaps(ctx, ai.RankGapsInput{Gaps: candidates, Wardrobe: wardrobeCounts(in.Pieces), Taste: promptTaste(ctx, s.taste)})
	if err != nil {
		return fmt.Errorf("failed to rank gaps: %w", err)
	}
	encoded, err := json.Marshal(gapRankingResult{Fingerprint: gapFingerprint(given), Ranked: ai.SanitizeGapRanking(ranked, candidates)})
	if err != nil {
		return fmt.Errorf("failed to marshal gap ranking: %w", err)
	}
	kind, id := scope.resource()
	if err := workflow.markCompleted(ctx, jobID, encoded, kind, id); err != nil {
		return fmt.Errorf("failed to mark gap ranking completed: %w", err)
	}
	return nil
}

func (s *OutfitGapsService) WantNewOutfits(ctx context.Context, want Want) (WantOutfits, bool, error) {
	slot, ok := wantSlot(want.Category)
	if !ok {
		return WantOutfits{}, false, nil
	}
	candidate := outfitformula.Piece{Slot: slot, Formality: want.Formality}
	if !swatchless(slot) {
		candidate.Swatch = cmp.Or(want.Swatch, colours.Match(want.Name))
	}
	in, err := s.wardrobeInput(ctx)
	if err != nil {
		return WantOutfits{}, false, err
	}
	return WantOutfits{NewOutfits: outfitformula.NewCores(in, candidate), UpperBound: want.Formality == ""}, true, nil
}

func (s *OutfitGapsService) wardrobeInput(ctx context.Context) (outfitformula.Input, error) {
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return outfitformula.Input{}, fmt.Errorf("failed to list items: %w", err)
	}
	in, err := s.formula.Prepare(ctx, items)
	if err != nil {
		return outfitformula.Input{}, fmt.Errorf("failed to prepare outfit formula: %w", err)
	}
	return in, nil
}

func (s *OutfitGapsService) AddGapToWishlist(ctx context.Context, in AddGapInput) (AddGapResult, error) {
	lead, err := parseGapKey(in.Key)
	if err != nil {
		return AddGapResult{}, err
	}
	if in.CollectionID != nil {
		if _, err := s.scopeItems(ctx, GapScope{UserID: in.UserID, CollectionID: in.CollectionID}); err != nil {
			return AddGapResult{}, err
		}
	}
	chosen := lead
	if in.Swatch != "" {
		if swatchless(lead.Slot) || !colours.Valid(in.Swatch) {
			return AddGapResult{}, fmt.Errorf("%w: swatch %q doesn't fit %s", ErrInvalidGap, in.Swatch, in.Key)
		}
		chosen.Swatch = in.Swatch
	}
	wardrobe, err := s.wardrobeInput(ctx)
	if err != nil {
		return AddGapResult{}, err
	}
	n := outfitformula.NewCores(wardrobe, chosen)
	name := GapName(chosen.Slot, chosen.Swatch, chosen.Formality)
	if chosen.Swatch == lead.Swatch {
		aiName, err := s.freshRankedName(ctx, GapScope{UserID: in.UserID, CollectionID: in.CollectionID}, in.Key)
		if err != nil {
			return AddGapResult{}, err
		}
		name = cmp.Or(aiName, name)
	}
	want, err := s.wishlist.CreateWant(ctx, CreateWantInput{
		Kind: WantStyle, Name: name, Category: gapSlotCategories[chosen.Slot],
		Swatch: chosen.Swatch, Formality: chosen.Formality,
		Notes: fmt.Sprintf("%s (gap, %s)", PlusOutfits(n), s.now().In(clock.Location(ctx)).Format("Jan 2006")),
	})
	if err != nil {
		return AddGapResult{}, fmt.Errorf("failed to create want: %w", err)
	}
	return AddGapResult{Want: want, NewOutfits: n}, nil
}

func (s *OutfitGapsService) freshRankedName(ctx context.Context, scope GapScope, key string) (string, error) {
	_, completed, err := s.rankingJobs(ctx, scope)
	if err != nil || completed == nil {
		return "", err
	}
	saved, err := decodeGapRanking(*completed)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(saved.Ranked, func(r ai.RankedGap) bool { return r.Key == key && r.Name != "" })
	if i < 0 {
		return "", nil
	}
	rows, err := s.ruleGaps(ctx, scope)
	if err != nil {
		return "", err
	}
	if gapFingerprint(rows) != saved.Fingerprint {
		return "", nil
	}
	return saved.Ranked[i].Name, nil
}

func PlusOutfits(n int) string {
	if n == 1 {
		return "+1 outfit"
	}
	return fmt.Sprintf("+%d outfits", n)
}

func GapName(slot outfitformula.Slot, swatch, level string) string {
	label := formality.Label(level)
	if swatchless(slot) || swatch == "" {
		return fmt.Sprintf("%s %s", label, gapSlotNouns[slot])
	}
	return fmt.Sprintf("%s %s · %s", swatch, gapSlotNouns[slot], strings.ToLower(label))
}

func swatchless(slot outfitformula.Slot) bool {
	return slot == outfitformula.SlotShoes || slot == outfitformula.SlotDress
}

func gapCandidates() []outfitformula.Piece {
	var out []outfitformula.Piece
	for _, slot := range gapSlotOrder {
		for _, level := range formality.Values {
			if swatchless(slot) {
				out = append(out, outfitformula.Piece{Slot: slot, Formality: level})
				continue
			}
			for _, swatch := range colours.Swatches {
				out = append(out, outfitformula.Piece{Slot: slot, Swatch: swatch, Formality: level})
			}
		}
	}
	return out
}

func gapKey(p outfitformula.Piece) string {
	return fmt.Sprintf("%s:%s:%s", gapSlotKeys[p.Slot], p.Swatch, p.Formality)
}

func parseGapKey(key string) (outfitformula.Piece, error) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 {
		return outfitformula.Piece{}, fmt.Errorf("%w: key %q", ErrInvalidGap, key)
	}
	p := outfitformula.Piece{Swatch: parts[1], Formality: parts[2]}
	found := false
	for slot, name := range gapSlotKeys {
		if name == parts[0] {
			p.Slot, found = slot, true
		}
	}
	_, levelOK := formality.Rank(p.Formality)
	swatchOK := colours.Valid(p.Swatch)
	if found && swatchless(p.Slot) {
		swatchOK = p.Swatch == ""
	}
	if !found || !levelOK || !swatchOK {
		return outfitformula.Piece{}, fmt.Errorf("%w: key %q", ErrInvalidGap, key)
	}
	return p, nil
}

func ownedCombos(pieces []outfitformula.Piece) map[string]bool {
	owned := map[string]bool{}
	for _, p := range pieces {
		if _, core := gapSlotKeys[p.Slot]; !core {
			continue
		}
		if _, ok := formality.Rank(p.Formality); !ok {
			continue
		}
		if swatchless(p.Slot) {
			p.Swatch = ""
		} else if p.Swatch == "" {
			continue
		}
		owned[gapKey(outfitformula.Piece{Slot: p.Slot, Swatch: p.Swatch, Formality: p.Formality})] = true
	}
	return owned
}

type gapScore struct {
	piece      outfitformula.Piece
	newOutfits int
	good, ok   int
}

func scoreGaps(in outfitformula.Input) []gapScore {
	owned := ownedCombos(in.Pieces)
	harmonies := outfitformula.EffectiveHarmonies(in.Overrides)
	wearsDresses := slices.ContainsFunc(in.Pieces, func(p outfitformula.Piece) bool { return p.Slot == outfitformula.SlotDress })
	var out []gapScore
	for _, c := range gapCandidates() {
		if owned[gapKey(c)] || (c.Slot == outfitformula.SlotDress && !wearsDresses) {
			continue
		}
		n := outfitformula.NewCores(in, c)
		if n == 0 {
			continue
		}
		score := gapScore{piece: c, newOutfits: n}
		score.good, score.ok = pairings(in.Pieces, c, harmonies)
		out = append(out, score)
	}
	return out
}

func pairings(pieces []outfitformula.Piece, c outfitformula.Piece, harmonies outfitformula.Harmonies) (good, ok int) {
	var opposite outfitformula.Slot
	switch c.Slot {
	case outfitformula.SlotTop:
		opposite = outfitformula.SlotBottom
	case outfitformula.SlotBottom:
		opposite = outfitformula.SlotTop
	default:
		return 0, 0
	}
	for _, p := range pieces {
		if p.Slot != opposite {
			continue
		}
		switch harmonies.Level(c.Swatch, p.Swatch) {
		case outfitformula.LevelGood:
			good++
		case outfitformula.LevelOK:
			ok++
		}
	}
	return good, ok
}

func compareGapTie(a, b gapScore) int {
	neutralA, neutralB := slices.Contains(neutralSwatches, a.piece.Swatch), slices.Contains(neutralSwatches, b.piece.Swatch)
	neutral := 0
	if neutralA != neutralB {
		neutral = 1
		if neutralA {
			neutral = -1
		}
	}
	return cmp.Or(
		neutral,
		cmp.Compare(b.good, a.good),
		cmp.Compare(a.ok, b.ok),
		cmp.Compare(slices.Index(colours.Swatches, a.piece.Swatch), slices.Index(colours.Swatches, b.piece.Swatch)),
	)
}

type gapGroup struct {
	slot  outfitformula.Slot
	level string
}

func groupGaps(scores []gapScore) []Gap {
	groups := map[gapGroup][]gapScore{}
	for _, s := range scores {
		key := gapGroup{slot: s.piece.Slot, level: s.piece.Formality}
		groups[key] = append(groups[key], s)
	}
	rows := make([]Gap, 0, len(groups))
	for _, members := range groups {
		slices.SortFunc(members, func(a, b gapScore) int {
			return cmp.Or(cmp.Compare(b.newOutfits, a.newOutfits), compareGapTie(a, b))
		})
		lead := members[0]
		row := Gap{
			Key: gapKey(lead.piece), Slot: lead.piece.Slot, Swatch: lead.piece.Swatch, Formality: lead.piece.Formality,
			NewOutfits: lead.newOutfits, Name: GapName(lead.piece.Slot, lead.piece.Swatch, lead.piece.Formality),
		}
		for _, m := range members[1:] {
			if m.newOutfits == lead.newOutfits {
				row.AlsoIn = append(row.AlsoIn, m.piece.Swatch)
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Gap) int {
		rankA, _ := formality.Rank(a.Formality)
		rankB, _ := formality.Rank(b.Formality)
		return cmp.Or(
			cmp.Compare(b.NewOutfits, a.NewOutfits),
			cmp.Compare(slices.Index(gapSlotOrder, a.Slot), slices.Index(gapSlotOrder, b.Slot)),
			cmp.Compare(rankA, rankB),
		)
	})
	return rows[:min(len(rows), MaxGaps)]
}

func wantSlot(category string) (outfitformula.Slot, bool) {
	for slot, c := range gapSlotCategories {
		if c == category {
			return slot, true
		}
	}
	return 0, false
}

func wantMatches(want Want, slot outfitformula.Slot, swatch, level string) bool {
	wanted, ok := wantSlot(want.Category)
	if !ok || wanted != slot {
		return false
	}
	if want.Formality != "" && want.Formality != level {
		return false
	}
	if swatchless(slot) {
		return true
	}
	return want.Swatch != "" && want.Swatch == swatch
}

func markWanted(rows []Gap, wants []Want) {
	for i := range rows {
		row := &rows[i]
		wanted := func(swatch string) bool {
			return slices.ContainsFunc(wants, func(w Want) bool { return wantMatches(w, row.Slot, swatch, row.Formality) })
		}
		row.Wanted = wanted(row.Swatch)
		row.WantedIn = nil
		for _, swatch := range row.AlsoIn {
			if wanted(swatch) {
				row.WantedIn = append(row.WantedIn, swatch)
			}
		}
	}
}

func gapFingerprint(rows []Gap) string {
	lines := make([]string, 0, gapsRanked)
	for _, g := range rows[:min(len(rows), gapsRanked)] {
		lines = append(lines, fmt.Sprintf("%s=%d", g.Key, g.NewOutfits))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func applyGapRanking(rows []Gap, saved gapRankingResult) ([]Gap, bool) {
	out := slices.Clone(rows)
	position := make(map[string]int, len(saved.Ranked))
	for i, r := range saved.Ranked {
		if _, seen := position[r.Key]; !seen {
			position[r.Key] = i
		}
	}
	for i := range out {
		if p, ok := position[out[i].Key]; ok {
			r := saved.Ranked[p]
			out[i].Name = cmp.Or(r.Name, out[i].Name)
			out[i].Reason = r.Reason
		}
	}
	if gapFingerprint(rows) != saved.Fingerprint {
		return out, true
	}
	top := out[:min(len(out), gapsRanked)]
	slices.SortStableFunc(top, func(a, b Gap) int {
		pa, okA := position[a.Key]
		pb, okB := position[b.Key]
		if !okA {
			pa = len(saved.Ranked)
		}
		if !okB {
			pb = len(saved.Ranked)
		}
		return cmp.Compare(pa, pb)
	})
	return out, false
}

func wardrobeCounts(pieces []outfitformula.Piece) []ai.WardrobeCount {
	type key struct {
		slot          outfitformula.Slot
		swatch, level string
	}
	counts := map[key]int{}
	for _, p := range pieces {
		if _, core := gapSlotKeys[p.Slot]; core {
			counts[key{slot: p.Slot, swatch: p.Swatch, level: p.Formality}]++
		}
	}
	out := make([]ai.WardrobeCount, 0, len(counts))
	for k, n := range counts {
		out = append(out, ai.WardrobeCount{Slot: gapSlotNouns[k.slot], Swatch: k.swatch, Formality: k.level, Count: n})
	}
	slices.SortFunc(out, func(a, b ai.WardrobeCount) int {
		return cmp.Or(cmp.Compare(a.Slot, b.Slot), cmp.Compare(a.Swatch, b.Swatch), cmp.Compare(a.Formality, b.Formality))
	})
	return out
}
