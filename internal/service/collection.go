package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/outfitformula"
)

var (
	ErrCollectionNotFound  = errors.New("collection not found")
	ErrCollectionNameTaken = errors.New("collection name taken")
	ErrEmptyCollection     = errors.New("collection has no wearable items")
	ErrInvalidCollection   = errors.New("invalid collection")
)

const (
	MaxCollectionName        = 60
	MaxCollectionDescription = 500
	MaxCollectionTarget      = 200
	CollectionOutfitLimit    = 12
)

var CollectionSeasons = []string{"spring", "summer", "autumn", "winter"}

var slotLabels = []string{"Tops", "Bottoms", "Dresses", "Shoes", "Layers", "Accessories"}

type Collection struct {
	ID          uuid.UUID
	Name        string
	Description string
	Season      string
	Target      *int
	Active      int
	Items       []Item
	Preview     []Item
	CreatedAt   time.Time
}

func (c Collection) Complete() bool {
	return c.Target != nil && c.Active >= *c.Target
}

type CollectionDetail struct {
	Collection
	Groups   []SlotGroup
	Archived []Item
	Count    outfitformula.Result
	Outfits  []Outfit
	More     bool
}

type SlotGroup struct {
	Label string
	Items []Item
}

type CollectionMembership struct {
	Collection
	Member bool
}

type CollectionWrite struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Name        string
	Description string
	Season      string
	Target      *int
	ItemIDs     []uuid.UUID
}

type CreateCollectionInput struct {
	UserID       uuid.UUID
	Name         string
	Description  string
	Season       string
	Target       *int
	ItemIDs      []uuid.UUID
	FromOutfitID *uuid.UUID
	FromTripID   *uuid.UUID
}

type UpdateCollectionInput struct {
	ID          uuid.UUID
	Name        string
	Description string
	Season      string
	Target      *int
}

type CollectionStore interface {
	ListCollections(ctx context.Context, season string) ([]Collection, error)
	GetCollection(ctx context.Context, id uuid.UUID) (Collection, error)
	CreateCollection(ctx context.Context, in CollectionWrite) (Collection, error)
	UpdateCollection(ctx context.Context, in CollectionWrite) (Collection, error)
	DeleteCollection(ctx context.Context, id uuid.UUID) error
	AddCollectionItems(ctx context.Context, id uuid.UUID, itemIDs []uuid.UUID) (int, error)
	RemoveCollectionItem(ctx context.Context, id, itemID uuid.UUID) error
	ListCollectionsForItem(ctx context.Context, itemID uuid.UUID) ([]CollectionMembership, error)
	ListCollectionItemIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
	ListTripItemIDs(ctx context.Context, tripID uuid.UUID) ([]uuid.UUID, error)
}

type CollectionItemReader interface {
	SearchItems(ctx context.Context, filter ItemFilter) ([]Item, error)
}

type CollectionOutfitReader interface {
	GetOutfit(ctx context.Context, id uuid.UUID) (Outfit, error)
	FilterOutfits(ctx context.Context, filter OutfitFilter) ([]Outfit, error)
}

type CollectionService struct {
	store   CollectionStore
	items   CollectionItemReader
	outfits CollectionOutfitReader
	formula *OutfitFormulaService
}

type NewCollectionServiceInput struct {
	Store   CollectionStore
	Items   CollectionItemReader
	Outfits CollectionOutfitReader
	Formula *OutfitFormulaService
}

func NewCollectionService(in NewCollectionServiceInput) *CollectionService {
	return &CollectionService{store: in.Store, items: in.Items, outfits: in.Outfits, formula: in.Formula}
}

func NormalizeCollectionName(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

func SlotLabel(item Item) string {
	slot, ok := formulaSlot(item)
	if !ok {
		return "Accessories"
	}
	switch slot {
	case outfitformula.SlotTop:
		return "Tops"
	case outfitformula.SlotBottom:
		return "Bottoms"
	case outfitformula.SlotDress:
		return "Dresses"
	case outfitformula.SlotShoes:
		return "Shoes"
	default:
		return "Layers"
	}
}

func GroupBySlot(items []Item) []SlotGroup {
	byLabel := map[string][]Item{}
	for _, item := range items {
		label := SlotLabel(item)
		byLabel[label] = append(byLabel[label], item)
	}
	groups := make([]SlotGroup, 0, len(byLabel))
	for _, label := range slotLabels {
		if len(byLabel[label]) > 0 {
			groups = append(groups, SlotGroup{Label: label, Items: byLabel[label]})
		}
	}
	return groups
}

func (s *CollectionService) List(ctx context.Context, season string) ([]Collection, error) {
	collections, err := s.store.ListCollections(ctx, season)
	if err != nil {
		return nil, fmt.Errorf("failed to list collections: %w", err)
	}
	for i := range collections {
		collections[i].Preview = collectionPreview(collections[i].Items)
	}
	return collections, nil
}

func (s *CollectionService) Summary(ctx context.Context, id uuid.UUID) (Collection, error) {
	collection, err := s.store.GetCollection(ctx, id)
	if err != nil {
		return Collection{}, fmt.Errorf("failed to get collection: %w", err)
	}
	return collection, nil
}

func (s *CollectionService) MemberIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.store.ListCollectionItemIDs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to list collection members: %w", err)
	}
	return ids, nil
}

func (s *CollectionService) Get(ctx context.Context, id uuid.UUID) (CollectionDetail, error) {
	collection, err := s.store.GetCollection(ctx, id)
	if err != nil {
		return CollectionDetail{}, fmt.Errorf("failed to get collection: %w", err)
	}
	current, archived, err := s.members(ctx, id)
	if err != nil {
		return CollectionDetail{}, err
	}

	detail := CollectionDetail{Collection: collection, Groups: GroupBySlot(current), Archived: archived}
	detail.Active = activeCount(detail.Groups)

	detail.Count, err = s.formula.Count(ctx, slices.Concat(current, archived))
	if err != nil {
		return CollectionDetail{}, fmt.Errorf("failed to count collection outfits: %w", err)
	}

	outfits, err := s.outfits.FilterOutfits(ctx, OutfitFilter{Collection: &id, Sort: SortNewest})
	if err != nil {
		return CollectionDetail{}, fmt.Errorf("failed to list collection outfits: %w", err)
	}
	if len(outfits) > CollectionOutfitLimit {
		outfits, detail.More = outfits[:CollectionOutfitLimit], true
	}
	detail.Outfits = outfits
	return detail, nil
}

func (s *CollectionService) Create(ctx context.Context, in CreateCollectionInput) (Collection, error) {
	write, err := collectionWrite(in.Name, in.Description, in.Season, in.Target)
	if err != nil {
		return Collection{}, err
	}
	write.UserID = in.UserID

	sources := 0
	for _, set := range []bool{len(in.ItemIDs) > 0, in.FromOutfitID != nil, in.FromTripID != nil} {
		if set {
			sources++
		}
	}
	if sources > 1 {
		return Collection{}, fmt.Errorf("%w: pick items, an outfit or a trip, not more than one", ErrInvalidCollection)
	}

	write.ItemIDs, err = s.sourceItemIDs(ctx, in)
	if err != nil {
		return Collection{}, err
	}
	collection, err := s.store.CreateCollection(ctx, write)
	if err != nil {
		return Collection{}, fmt.Errorf("failed to create collection: %w", err)
	}
	return collection, nil
}

func (s *CollectionService) sourceItemIDs(ctx context.Context, in CreateCollectionInput) ([]uuid.UUID, error) {
	switch {
	case in.FromOutfitID != nil:
		outfit, err := s.outfits.GetOutfit(ctx, *in.FromOutfitID)
		if err != nil {
			return nil, fmt.Errorf("failed to get source outfit: %w", err)
		}
		ids := make([]uuid.UUID, 0, len(outfit.Items))
		for _, item := range outfit.Items {
			ids = append(ids, item.ID)
		}
		return ids, nil
	case in.FromTripID != nil:
		ids, err := s.store.ListTripItemIDs(ctx, *in.FromTripID)
		if err != nil {
			return nil, fmt.Errorf("failed to list source trip items: %w", err)
		}
		return ids, nil
	}
	return dedupeIDs(in.ItemIDs), nil
}

func (s *CollectionService) Update(ctx context.Context, in UpdateCollectionInput) (Collection, error) {
	write, err := collectionWrite(in.Name, in.Description, in.Season, in.Target)
	if err != nil {
		return Collection{}, err
	}
	write.ID = in.ID
	collection, err := s.store.UpdateCollection(ctx, write)
	if err != nil {
		return Collection{}, fmt.Errorf("failed to update collection: %w", err)
	}
	return collection, nil
}

func (s *CollectionService) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.store.DeleteCollection(ctx, id); err != nil {
		return fmt.Errorf("failed to delete collection: %w", err)
	}
	return nil
}

func (s *CollectionService) AddItems(ctx context.Context, id uuid.UUID, itemIDs []uuid.UUID) (int, error) {
	if _, err := s.store.GetCollection(ctx, id); err != nil {
		return 0, fmt.Errorf("failed to get collection: %w", err)
	}
	n, err := s.store.AddCollectionItems(ctx, id, dedupeIDs(itemIDs))
	if err != nil {
		return 0, fmt.Errorf("failed to add collection items: %w", err)
	}
	return n, nil
}

func (s *CollectionService) RemoveItem(ctx context.Context, id, itemID uuid.UUID) error {
	if _, err := s.store.GetCollection(ctx, id); err != nil {
		return fmt.Errorf("failed to get collection: %w", err)
	}
	if err := s.store.RemoveCollectionItem(ctx, id, itemID); err != nil {
		return fmt.Errorf("failed to remove collection item: %w", err)
	}
	return nil
}

func (s *CollectionService) ForItem(ctx context.Context, itemID uuid.UUID) ([]CollectionMembership, error) {
	memberships, err := s.store.ListCollectionsForItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list collections for item: %w", err)
	}
	return memberships, nil
}

func (s *CollectionService) ActiveMembers(ctx context.Context, id uuid.UUID) ([]Item, error) {
	if _, err := s.store.GetCollection(ctx, id); err != nil {
		return nil, fmt.Errorf("failed to get collection: %w", err)
	}
	current, err := s.items.SearchItems(ctx, ItemFilter{Collection: &id})
	if err != nil {
		return nil, fmt.Errorf("failed to list collection items: %w", err)
	}
	return slices.DeleteFunc(current, func(item Item) bool { return item.IsDraft }), nil
}

func (s *CollectionService) ActiveItemIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	active, err := s.ActiveMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(active))
	wearable := false
	for _, item := range active {
		ids = append(ids, item.ID)
		if _, ok := formulaSlot(item); ok {
			wearable = true
		}
	}
	if !wearable {
		return nil, ErrEmptyCollection
	}
	return ids, nil
}

func (s *CollectionService) members(ctx context.Context, id uuid.UUID) ([]Item, []Item, error) {
	current, err := s.items.SearchItems(ctx, ItemFilter{Collection: &id})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list collection items: %w", err)
	}
	archived, err := s.items.SearchItems(ctx, ItemFilter{Collection: &id, Archived: true})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list archived collection items: %w", err)
	}
	return current, archived, nil
}

func activeCount(groups []SlotGroup) int {
	active := 0
	for _, group := range groups {
		for _, item := range group.Items {
			if !item.IsDraft {
				active++
			}
		}
	}
	return active
}

var previewSlots = []outfitformula.Slot{outfitformula.SlotTop, outfitformula.SlotBottom, outfitformula.SlotShoes, outfitformula.SlotLayer}

func collectionPreview(items []Item) []Item {
	byWear := slices.Clone(items)
	slices.SortStableFunc(byWear, func(a, b Item) int { return b.WearCount - a.WearCount })

	picks := map[outfitformula.Slot]Item{}
	var accessory *Item
	for i, item := range byWear {
		slot, ok := formulaSlot(item)
		if !ok {
			if accessory == nil {
				accessory = &byWear[i]
			}
			continue
		}
		// Layer and dress share the fourth card.
		if slot == outfitformula.SlotDress {
			slot = outfitformula.SlotLayer
		}
		if _, taken := picks[slot]; !taken {
			picks[slot] = item
		}
	}

	preview := []Item{}
	for _, slot := range previewSlots {
		if item, ok := picks[slot]; ok {
			preview = append(preview, item)
		}
	}
	if len(preview) == 0 && accessory != nil {
		preview = append(preview, *accessory)
	}
	return preview
}

func collectionWrite(name, description, season string, target *int) (CollectionWrite, error) {
	name = NormalizeCollectionName(name)
	description = strings.TrimSpace(description)
	switch {
	case name == "" || utf8.RuneCountInString(name) > MaxCollectionName:
		return CollectionWrite{}, fmt.Errorf("%w: name must be 1-%d characters", ErrInvalidCollection, MaxCollectionName)
	case utf8.RuneCountInString(description) > MaxCollectionDescription:
		return CollectionWrite{}, fmt.Errorf("%w: description is over %d characters", ErrInvalidCollection, MaxCollectionDescription)
	case season != "" && !slices.Contains(CollectionSeasons, season):
		return CollectionWrite{}, fmt.Errorf("%w: unknown season %q", ErrInvalidCollection, season)
	case target != nil && (*target < 1 || *target > MaxCollectionTarget):
		return CollectionWrite{}, fmt.Errorf("%w: target must be 1-%d", ErrInvalidCollection, MaxCollectionTarget)
	}
	return CollectionWrite{Name: name, Description: description, Season: season, Target: target}, nil
}

func dedupeIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
