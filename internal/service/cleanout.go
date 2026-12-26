package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
)

const (
	CleanoutKeep   = "keep"
	CleanoutSell   = "sell"
	CleanoutDonate = "donate"
	CleanoutRepair = "repair"
	CleanoutSkip   = "skip"

	CleanoutNotWornMonths = 6
	cleanoutRecentDays    = 14
)

var (
	ErrInvalidCleanoutScope    = errors.New("invalid clean-out scope")
	ErrInvalidCleanoutDecision = errors.New("invalid clean-out decision")
	ErrInvalidCleanoutWhy      = errors.New("invalid clean-out why")
)

const CleanoutDefaultWhy = "not_my_style"


var CleanoutDecisions = []string{CleanoutKeep, CleanoutSell, CleanoutDonate, CleanoutRepair, CleanoutSkip}

type CleanoutScope struct {
	Category      string `json:"category,omitempty"`
	NotWornMonths int    `json:"not_worn_months,omitempty"`
}

type CleanoutDecision struct {
	ItemID    uuid.UUID
	Decision  string
	DecidedAt time.Time
}

type CleanoutSession struct {
	ID        uuid.UUID
	Scope     CleanoutScope
	StartedAt time.Time
	Decisions []CleanoutDecision
}

type CleanoutDecisionInput struct {
	SessionID uuid.UUID
	ItemID    uuid.UUID
	Decision  string
}

type CleanoutStore interface {
	OpenCleanoutSession(ctx context.Context) (CleanoutSession, error)
	CreateCleanoutSession(ctx context.Context, scope CleanoutScope) (CleanoutSession, error)
	UpsertCleanoutDecision(ctx context.Context, in CleanoutDecisionInput) error
	UndoCleanoutDecision(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error)
	DiscardCleanoutSession(ctx context.Context, sessionID uuid.UUID) error
	ApplyCleanoutSession(ctx context.Context, sessionID uuid.UUID) error
	LastCleanoutFollowUp(ctx context.Context) (CleanoutFollowUp, error)
}

type CleanoutFollowUpItem struct {
	Item         Item
	RepairLogged bool
}

type CleanoutFollowUp struct {
	SessionID uuid.UUID
	AppliedAt time.Time
	Sell      []CleanoutFollowUpItem
	Repair    []CleanoutFollowUpItem
}

type CleanoutArchiver interface {
	BulkUpdate(ctx context.Context, in BulkItemsInput) (BulkResult, error)
}

type CleanoutApplyInput struct {
	SessionID uuid.UUID
	Why       string
}

func (f CleanoutFollowUp) Outstanding() int {
	n := 0
	for _, it := range f.Sell {
		if !it.Item.Archived {
			n++
		}
	}
	for _, it := range f.Repair {
		if !it.Item.Archived && !it.RepairLogged {
			n++
		}
	}
	return n
}

type CleanoutItems interface {
	ListItems(ctx context.Context) ([]Item, error)
}

type CleanoutWears interface {
	ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error)
}

func (s CleanoutScope) Label() string {
	switch {
	case s.NotWornMonths > 0:
		return fmt.Sprintf("Not worn in %d months", s.NotWornMonths)
	case s.Category != "":
		return s.Category
	default:
		return "All"
	}
}

type CleanoutScopeOption struct {
	Scope CleanoutScope
	Label string
	Count int
}

type CleanoutCard struct {
	Item        Item
	LastWorn    time.Time
	CostPerWear *Money
}

type CleanoutDeck struct {
	Session CleanoutSession
	Cards   []CleanoutCard
	Total   int
	Tally   map[string]int
	Groups  map[string][]Item
}

func (d CleanoutDeck) Decided() int {
	return d.Total - len(d.Cards)
}

func (d CleanoutDeck) Current() (CleanoutCard, bool) {
	if len(d.Cards) == 0 {
		return CleanoutCard{}, false
	}
	return d.Cards[0], true
}

type BuildCleanoutDeckInput struct {
	Session  CleanoutSession
	Items    []Item
	LastWorn map[uuid.UUID]time.Time
	Today    time.Time
}

func BuildCleanoutDeck(in BuildCleanoutDeckInput) CleanoutDeck {
	decided := make(map[uuid.UUID]string, len(in.Session.Decisions))
	for _, d := range in.Session.Decisions {
		decided[d.ItemID] = d.Decision
	}
	inScope := cleanoutScopeItems(cleanoutScopeItemsInput{Scope: in.Session.Scope, Items: in.Items, LastWorn: in.LastWorn, Today: in.Today})
	deck := CleanoutDeck{Session: in.Session, Total: len(inScope), Tally: map[string]int{}}
	for _, item := range inScope {
		if decision, ok := decided[item.ID]; ok {
			deck.Tally[decision]++
			if deck.Groups == nil {
				deck.Groups = map[string][]Item{}
			}
			deck.Groups[decision] = append(deck.Groups[decision], item)
			continue
		}
		card := CleanoutCard{Item: item, LastWorn: in.LastWorn[item.ID]}
		if net, ok := ItemNetCost(item); ok {
			if perWear, ok := net.PerWear(item.WearCount); ok {
				card.CostPerWear = &perWear
			}
		}
		deck.Cards = append(deck.Cards, card)
	}
	for _, group := range deck.Groups {
		slices.SortStableFunc(group, func(a, b Item) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID.String(), b.ID.String()))
		})
	}
	slices.SortStableFunc(deck.Cards, func(a, b CleanoutCard) int {
		return cmp.Or(
			compareBool(boughtRecently(a.Item, in.Today), boughtRecently(b.Item, in.Today)),
			cmp.Compare(wearsPerMonth(a.Item, in.Today), wearsPerMonth(b.Item, in.Today)),
			cmp.Compare(a.Item.WearCount, b.Item.WearCount),
			ownedSince(a.Item, time.UTC).Compare(ownedSince(b.Item, time.UTC)),
			cmp.Compare(a.Item.Name, b.Item.Name),
			cmp.Compare(a.Item.ID.String(), b.Item.ID.String()),
		)
	})
	return deck
}

type cleanoutScopeItemsInput struct {
	Scope    CleanoutScope
	Items    []Item
	LastWorn map[uuid.UUID]time.Time
	Today    time.Time
}

func cleanoutScopeItems(in cleanoutScopeItemsInput) []Item {
	var cutoff time.Time
	if in.Scope.NotWornMonths > 0 {
		cutoff = in.Today.AddDate(0, -in.Scope.NotWornMonths, 0)
	}
	var out []Item
	for _, item := range in.Items {
		if item.IsDraft || item.Archived || (in.Scope.Category != "" && item.Category != in.Scope.Category) {
			continue
		}
		if !cutoff.IsZero() && (!ownedSince(item, time.UTC).Before(cutoff) || !in.LastWorn[item.ID].Before(cutoff)) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func boughtRecently(item Item, today time.Time) bool {
	return ownedSince(item, time.UTC).After(today.AddDate(0, 0, -cleanoutRecentDays))
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

func wearsPerMonth(item Item, today time.Time) float64 {
	months := max(today.Sub(ownedSince(item, time.UTC)).Hours()/hoursPerDay/daysPerMonth, 1)
	return float64(item.WearCount) / months
}

type CleanoutService struct {
	store    CleanoutStore
	items    CleanoutItems
	wears    CleanoutWears
	archiver CleanoutArchiver
}

type NewCleanoutServiceInput struct {
	Store    CleanoutStore
	Items    CleanoutItems
	Wears    CleanoutWears
	Archiver CleanoutArchiver
}

func NewCleanoutService(in NewCleanoutServiceInput) *CleanoutService {
	return &CleanoutService{store: in.Store, items: in.Items, wears: in.Wears, archiver: in.Archiver}
}

func (s *CleanoutService) Open(ctx context.Context) (CleanoutDeck, error) {
	session, err := s.store.OpenCleanoutSession(ctx)
	if err != nil {
		return CleanoutDeck{}, fmt.Errorf("failed to open clean-out session: %w", err)
	}
	return s.deal(ctx, session)
}

func (s *CleanoutService) Start(ctx context.Context, scope CleanoutScope) (CleanoutDeck, error) {
	if scope.NotWornMonths != 0 && scope.NotWornMonths != CleanoutNotWornMonths {
		return CleanoutDeck{}, ErrInvalidCleanoutScope
	}
	session, err := s.store.CreateCleanoutSession(ctx, scope)
	if err != nil {
		return CleanoutDeck{}, fmt.Errorf("failed to start clean-out session: %w", err)
	}
	return s.deal(ctx, session)
}

func (s *CleanoutService) Decide(ctx context.Context, in CleanoutDecisionInput) (CleanoutDeck, error) {
	if !slices.Contains(CleanoutDecisions, in.Decision) {
		return CleanoutDeck{}, ErrInvalidCleanoutDecision
	}
	if err := s.store.UpsertCleanoutDecision(ctx, in); err != nil {
		return CleanoutDeck{}, fmt.Errorf("failed to decide on item %s: %w", in.ItemID, err)
	}
	return s.Open(ctx)
}

func (s *CleanoutService) Undo(ctx context.Context, sessionID uuid.UUID) (CleanoutDeck, error) {
	itemID, err := s.store.UndoCleanoutDecision(ctx, sessionID)
	if err != nil {
		return CleanoutDeck{}, fmt.Errorf("failed to undo clean-out decision: %w", err)
	}
	deck, err := s.Open(ctx)
	if err != nil {
		return CleanoutDeck{}, err
	}
	if i := slices.IndexFunc(deck.Cards, func(c CleanoutCard) bool { return c.Item.ID == itemID }); i > 0 {
		card := deck.Cards[i]
		deck.Cards = slices.Insert(slices.Delete(deck.Cards, i, i+1), 0, card)
	}
	return deck, nil
}

func (s *CleanoutService) Discard(ctx context.Context, sessionID uuid.UUID) error {
	if err := s.store.DiscardCleanoutSession(ctx, sessionID); err != nil {
		return fmt.Errorf("failed to end clean-out session: %w", err)
	}
	return nil
}

func (s *CleanoutService) Apply(ctx context.Context, in CleanoutApplyInput) ([]uuid.UUID, error) {
	why := cmp.Or(in.Why, CleanoutDefaultWhy)
	if !validArchiveOption(ArchiveWhys, why) {
		return nil, ErrInvalidCleanoutWhy
	}
	session, err := s.store.OpenCleanoutSession(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to open clean-out session: %w", err)
	}
	if session.ID != in.SessionID {
		return nil, fmt.Errorf("failed to apply clean-out session %s: %w", in.SessionID, ErrNotFound)
	}
	deck, err := s.deal(ctx, session)
	if err != nil {
		return nil, err
	}
	var donated []uuid.UUID
	if group := deck.Groups[CleanoutDonate]; len(group) > 0 {
		ids := make([]uuid.UUID, len(group))
		for i, item := range group {
			ids[i] = item.ID
		}
		res, err := s.archiver.BulkUpdate(ctx, BulkItemsInput{Action: BulkArchive, IDs: ids, Destination: "donated", Why: why})
		if err != nil {
			return nil, fmt.Errorf("failed to archive donated pieces: %w", err)
		}
		donated = res.ArchivedIDs
	}
	if err := s.store.ApplyCleanoutSession(ctx, in.SessionID); err != nil {
		return nil, fmt.Errorf("failed to apply clean-out session: %w", err)
	}
	return donated, nil
}

func (s *CleanoutService) FollowUp(ctx context.Context) (CleanoutFollowUp, error) {
	followUp, err := s.store.LastCleanoutFollowUp(ctx)
	if err != nil {
		return CleanoutFollowUp{}, fmt.Errorf("failed to load clean-out follow-up: %w", err)
	}
	if followUp.Outstanding() == 0 {
		return CleanoutFollowUp{}, fmt.Errorf("failed to load clean-out follow-up: %w", ErrNotFound)
	}
	return followUp, nil
}

func (s *CleanoutService) Scopes(ctx context.Context) ([]CleanoutScopeOption, error) {
	items, lastWorn, err := s.wardrobe(ctx)
	if err != nil {
		return nil, err
	}
	today := clock.Today(ctx)
	scopes := []CleanoutScope{{}, {NotWornMonths: CleanoutNotWornMonths}}
	for _, category := range cleanoutCategories(items) {
		scopes = append(scopes, CleanoutScope{Category: category})
	}
	options := make([]CleanoutScopeOption, len(scopes))
	for i, scope := range scopes {
		options[i] = CleanoutScopeOption{Scope: scope, Label: scope.Label(), Count: len(cleanoutScopeItems(cleanoutScopeItemsInput{Scope: scope, Items: items, LastWorn: lastWorn, Today: today}))}
	}
	return options, nil
}

func (s *CleanoutService) deal(ctx context.Context, session CleanoutSession) (CleanoutDeck, error) {
	items, lastWorn, err := s.wardrobe(ctx)
	if err != nil {
		return CleanoutDeck{}, err
	}
	return BuildCleanoutDeck(BuildCleanoutDeckInput{Session: session, Items: items, LastWorn: lastWorn, Today: clock.Today(ctx)}), nil
}

func (s *CleanoutService) wardrobe(ctx context.Context) ([]Item, map[uuid.UUID]time.Time, error) {
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list items: %w", err)
	}
	lastWorn, err := s.wears.ListLastWornDates(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list last worn dates: %w", err)
	}
	return items, lastWorn, nil
}

func cleanoutCategories(items []Item) []string {
	var categories []string
	for _, item := range items {
		if !item.IsDraft && !slices.Contains(categories, item.Category) {
			categories = append(categories, item.Category)
		}
	}
	slices.SortStableFunc(categories, func(a, b string) int {
		return cmp.Or(cmp.Compare(itemCategoryRank(a), itemCategoryRank(b)), cmp.Compare(a, b))
	})
	return categories
}
