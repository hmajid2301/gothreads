package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/service/patterns"
	"gothreads/internal/store/db"
)

var (
	ErrItemNotFound = errors.New("item not found")
	ErrInvalidItem  = errors.New("invalid item data")
)

type ItemQueries interface {
	CreateItem(ctx context.Context, input db.CreateItemParams) (db.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (db.GetItemRow, error)
	ListItems(ctx context.Context, archived bool) ([]db.ListItemsRow, error)
	ListCopies(ctx context.Context, groupID uuid.UUID) ([]db.ListCopiesRow, error)
	SetItemGroup(ctx context.Context, input db.SetItemGroupParams) (db.Item, error)
	CountWardrobeFacets(ctx context.Context) ([]db.CountWardrobeFacetsRow, error)
	ListLastWornDates(ctx context.Context) ([]db.ListLastWornDatesRow, error)
	CountArchivedByDestination(ctx context.Context) ([]db.CountArchivedByDestinationRow, error)
	SearchItems(ctx context.Context, filter db.SearchItemsParams) ([]db.SearchItemsRow, error)
	ListItemFilterValues(ctx context.Context) ([]db.ListItemFilterValuesRow, error)
	MaterialNameReader
	ListRetailers(ctx context.Context) ([]string, error)
	UpdateItem(ctx context.Context, input db.UpdateItemParams) (db.Item, error)
	SetItemArchived(ctx context.Context, input db.SetItemArchivedParams) (db.Item, error)
	SetItemFavourite(ctx context.Context, input db.SetItemFavouriteParams) (db.Item, error)
	SetItemInWash(ctx context.Context, input db.SetItemInWashParams) (db.Item, error)
	SetItemDraft(ctx context.Context, input db.SetItemDraftParams) (db.Item, error)
	SetItemCareAI(ctx context.Context, input db.SetItemCareAIParams) (int64, error)
	SetItemFormality(ctx context.Context, input db.SetItemFormalityParams) (db.Item, error)
	SetItemPattern(ctx context.Context, input db.SetItemPatternParams) (db.Item, error)
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
	ListItemPhotos(ctx context.Context, itemID uuid.UUID) ([]db.ListItemPhotosRow, error)
	SwapItemPhotoWithCover(ctx context.Context, input db.SwapItemPhotoWithCoverParams) (string, error)
	SumRepairCostsByItem(ctx context.Context, itemIDs []uuid.UUID) ([]db.SumRepairCostsByItemRow, error)
}

type RepairCostAttacher interface {
	AttachRepairCosts(ctx context.Context, items []Item) ([]Item, error)
}

type ItemTransactions interface {
	RecordReplacementImage(ctx context.Context, key string) error
	ReplaceCover(ctx context.Context, input ReplaceCoverInput) error
	ItemJobCompleter
	CreateItemPhoto(ctx context.Context, params CreateItemPhotoParams) (ItemPhoto, error)
	DeleteItemPhoto(ctx context.Context, input DeleteItemPhotoInput) error
	CreateClone(ctx context.Context, input CreateCloneInput) (Item, error)
	LinkCopy(ctx context.Context, input LinkCopyInput) error
}

type ImageStorage interface {
	UploadImage(ctx context.Context, userID uuid.UUID, data []byte, key string, contentType string) error
	GetImage(ctx context.Context, key string) ([]byte, string, error)
	DeleteImage(ctx context.Context, key string) error
}

type BgRemover interface {
	RemoveBackground(ctx context.Context, imageData []byte) ([]byte, error)
}

type ImageDescriber interface {
	AnalyzeImage(ctx context.Context, imageBase64 string) (ai.AnalyzeResult, error)
}

type CareAdvisor interface {
	SuggestCare(ctx context.Context, item ai.CareItem) ([]string, error)
	ReadCareLabel(ctx context.Context, in ai.CareLabelInput) (ai.CareLabelResult, error)
	ReadCareIcons(ctx context.Context, in ai.CareIconsInput) ([]carelabel.Instruction, error)
}

type StyleMatcher interface {
	FindStyleMatches(ctx context.Context, in ai.StyleMatchInput) (ai.StyleMatchResult, error)
}

type ItemService struct {
	logger       *slog.Logger
	queries      ItemQueries
	transactions ItemTransactions
	uploads      ItemUploadStore
	photos       ImageStorage
	rembg        BgRemover
	analyzer     ImageDescriber
	matcher      StyleMatcher
	care         CareAdvisor
	swatches     SwatchSuggester
	formality    FormalitySuggester
	patterns     PatternSuggester
	jobs         ItemJobDispatcher
	outfits      OutfitItemAppender
	bulk         ItemBulkStore
	objects      UploadObjectRecorder
	embeds       ItemEmbedEnqueuer
	lookAlikes   LookAlikeFilter
	ogCards      OGCardPurger
	now          func() time.Time
}

func (s *ItemService) WithOGCards(purger OGCardPurger) *ItemService {
	s.ogCards = purger
	return s
}

func (s *ItemService) WithOutfits(outfits OutfitItemAppender) *ItemService {
	s.outfits = outfits
	return s
}

type ItemImagePipeline struct {
	Storage           ImageStorage
	BackgroundRemover BgRemover
}

type ItemAI struct {
	Analyzer  ImageDescriber
	Matcher   StyleMatcher
	Care      CareAdvisor
	Swatches  SwatchSuggester
	Formality FormalitySuggester
	Patterns  PatternSuggester
}

type NewItemServiceInput struct {
	Logger       *slog.Logger
	Queries      ItemQueries
	Transactions ItemTransactions
	Uploads      ItemUploadStore
	Images       ItemImagePipeline
	AI           ItemAI
	Jobs         ItemJobDispatcher
	Objects      UploadObjectRecorder
	Now          func() time.Time
}

func NewItemService(input NewItemServiceInput) *ItemService {
	now := input.Now
	if now == nil {
		now = time.Now
	}
	return &ItemService{
		logger:       input.Logger,
		queries:      input.Queries,
		transactions: input.Transactions,
		uploads:      input.Uploads,
		photos:       input.Images.Storage,
		rembg:        input.Images.BackgroundRemover,
		analyzer:     input.AI.Analyzer,
		matcher:      input.AI.Matcher,
		care:         input.AI.Care,
		swatches:     input.AI.Swatches,
		formality:    input.AI.Formality,
		patterns:     input.AI.Patterns,
		jobs:         input.Jobs,
		objects:      input.Objects,
		now:          now,
	}
}

type Item struct {
	ID               uuid.UUID
	UserID           uuid.UUID
	Name             string
	Description      string
	Category         string
	Brand            string
	Color            string
	ColorSwatch      string
	Size             ItemSize
	Fit              ItemFit
	ImageURL         string
	WearCount        int
	Laundry          Laundry
	Price            *Money
	Retailer         string
	SourceURL        string
	AccessoryType    string
	OuterwearType    string
	Formality        string
	Pattern          string
	Materials        []Material
	WashingDetails   string
	CareInstructions []carelabel.Instruction
	AcquiredOn       *time.Time
	LaundryThreshold *int
	OutdoorLayer     *bool
	CareAI           string
	Favourite        bool
	InWash           bool
	InWashSince      *time.Time
	AtRepair         bool
	RepairDueOn      *time.Time
	RepairNextDueOn  *time.Time
	IsDraft          bool
	Seasons          []string
	Archived         bool
	ArchivedNote     string
	Archive          ArchiveDetails
	CreatedAt        time.Time
	Photos           []ItemPhoto
	GroupID          *uuid.UUID
	CopyCount        int
	RepairCosts      []RepairCost
}

type ItemFilter struct {
	Query    string
	Category string
	Brand    string
	Color    string
	Swatch   string
	Size     *Size
	Material string
	Archived bool
	Due      bool
	NotWorn  bool
	// Favourite and Season are preferences you browse by, not exclusions; untagged items only drop out while a season is chosen.
	Favourite   bool
	Season      string
	DraftsOnly  bool
	InWash      bool
	AtRepair    bool
	Fit         FitFilter
	Destination string
	Formality   string
	Pattern     string
	Collection  *uuid.UUID
	Sort        ItemSort
}

func (f ItemFilter) Active() bool {
	return f.Collection != nil || f.Query != "" || f.Category != "" || f.Brand != "" || f.Color != "" || f.Swatch != "" || f.Size != nil || f.Material != "" || f.Due || f.NotWorn || f.Favourite || f.Season != "" || f.DraftsOnly || f.InWash || f.AtRepair || f.Fit != "" || f.Destination != "" || f.Formality != "" || f.Pattern != ""
}

type ItemFilterValues struct {
	Brands    []string
	Swatches  []string
	Patterns  []string
	Sizes     []Size
	Materials []string
}

var AccessoryTypes = []string{"Bag", "Belt", "Hat", "Scarf", "Jewellery", "Watch", "Sunglasses", "Gloves", "Tie", "Socks", "Other"}

var OuterwearTypes = []string{"Jumper", "Cardigan", "Hoodie", "Sweatshirt", "Fleece", "Gilet", "Jacket", "Coat", "Blazer", "Suit", "Raincoat", "Other"}

type Money struct {
	Minor    int64
	Currency string
}

func (m Money) Decimal() string {
	sign, minor := "", m.Minor
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

func (m Money) PerWear(wears int) Money {
	if wears < 1 {
		return m
	}
	n := int64(wears)
	return Money{Minor: (m.Minor + n/2) / n, Currency: m.Currency}
}

type CreateItemInput struct {
	Name             string
	Description      string
	Category         string
	Brand            string
	Color            string
	ColorSwatch      string
	Size             ItemSize
	ImageURL         string
	Price            *Money
	Retailer         string
	SourceURL        string
	AccessoryType    string
	OuterwearType    string
	Formality        string
	Pattern          string
	Materials        []Material
	WashingDetails   string
	CareInstructions []carelabel.Instruction
	AcquiredOn       *time.Time
	LaundryThreshold *int
	OutdoorLayer     *bool
	Seasons          []string
	IsDraft          bool
	GroupID          *uuid.UUID
}

func (s *ItemService) CreateItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	if input.Name == "" || (input.Category == "" && !input.IsDraft) {
		return Item{}, ErrInvalidItem
	}
	formality, err := normalizeFormality(input.Formality)
	if err != nil {
		return Item{}, err
	}
	input.Formality = formality
	pattern, err := normalizePattern(input.Pattern)
	if err != nil {
		return Item{}, err
	}
	if pattern == "" {
		pattern = patterns.FromText(input.Color, input.Name)
	}
	input.Pattern = pattern
	materials, err := NormalizeMaterials(input.Materials)
	if err != nil {
		return Item{}, err
	}
	input.Materials = materials
	size, err := NormalizeItemSize(input.Category, input.Size)
	if err != nil {
		return Item{}, err
	}
	input.Size = size

	item, err := s.insertItem(ctx, userID, input)
	if err != nil {
		return Item{}, fmt.Errorf("failed to create item: %w", err)
	}

	return item, nil
}

func (s *ItemService) GetItem(ctx context.Context, itemID uuid.UUID) (Item, error) {
	row, err := s.queries.GetItem(ctx, itemID)
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to get item: %w", err)
	}
	photos, err := s.queries.ListItemPhotos(ctx, itemID)
	if err != nil {
		return Item{}, fmt.Errorf("failed to list item photos: %w", err)
	}
	item := ItemFromRow(row.Item)
	item.Laundry.Threshold = item.EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
	item.Photos = make([]ItemPhoto, len(photos))
	for i, photo := range photos {
		item.Photos[i] = ItemPhoto{ID: photo.ID, ImageURL: photo.ImageUrl, CreatedAt: rowTimestamp(photo.CreatedAt)}
	}
	attached, err := s.AttachRepairCosts(ctx, []Item{item})
	if err != nil {
		return Item{}, err
	}
	return attached[0], nil
}

func (s *ItemService) AttachRepairCosts(ctx context.Context, items []Item) ([]Item, error) {
	if len(items) == 0 {
		return items, nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	rows, err := s.queries.SumRepairCostsByItem(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to sum repair costs: %w", err)
	}
	costs := make(map[uuid.UUID][]RepairCost, len(rows))
	for _, row := range rows {
		costs[row.ItemID] = append(costs[row.ItemID], RepairCost{Total: Money{Minor: row.TotalMinor, Currency: row.Currency}, Repairs: int(row.Repairs)})
	}
	out := slices.Clone(items)
	for i := range out {
		out[i].RepairCosts = costs[out[i].ID]
	}
	return out, nil
}

func (s *ItemService) ListItems(ctx context.Context) ([]Item, error) {
	items, err := s.listItems(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}

	return items, nil
}

func (s *ItemService) SearchItems(ctx context.Context, filter ItemFilter) ([]Item, error) {
	rows, err := s.queries.SearchItems(ctx, itemSearchParams(filter))
	if err != nil {
		return nil, fmt.Errorf("failed to search items: %w", err)
	}
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = ItemFromRow(row.Item)
		items[i].Laundry.Threshold = items[i].EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
	}
	return items, nil
}

func (s *ItemService) ListItemFilterValues(ctx context.Context) (ItemFilterValues, error) {
	rows, err := s.queries.ListItemFilterValues(ctx)
	if err != nil {
		return ItemFilterValues{}, fmt.Errorf("failed to list item filter values: %w", err)
	}
	var values ItemFilterValues
	for _, row := range rows {
		switch row.Facet {
		case "brand":
			values.Brands = append(values.Brands, row.Value)
		case "color_swatch":
			values.Swatches = append(values.Swatches, row.Value)
		case "pattern":
			values.Patterns = append(values.Patterns, row.Value)
		case "size":
			if size, ok := ParseSizeKey(row.Value); ok {
				values.Sizes = append(values.Sizes, size)
			}
		case "material":
			values.Materials = append(values.Materials, row.Value)
		}
	}
	SortSizes(values.Sizes)
	values.Swatches = colours.Ordered(values.Swatches)
	values.Patterns = patterns.Ordered(values.Patterns)
	return values, nil
}

func (s *ItemService) ListArchivedItems(ctx context.Context) ([]Item, error) {
	items, err := s.listItems(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("failed to list archived items: %w", err)
	}

	return items, nil
}

type SetItemArchivedInput struct {
	ItemID   uuid.UUID
	Archived bool
	Note     string
	Details  ArchiveDetails
}

func (s *ItemService) SetItemArchived(ctx context.Context, input SetItemArchivedInput) (Item, error) {
	if !input.Archived {
		return s.writeArchived(ctx, db.SetItemArchivedParams{ID: input.ItemID})
	}
	item, err := s.loadItem(ctx, input.ItemID)
	if err != nil {
		return Item{}, err
	}
	details := input.Details
	if err := s.validateArchive(ctx, item, &details); err != nil {
		return Item{}, err
	}
	return s.writeArchived(ctx, archivedParams(input.ItemID, input.Note, details))
}

func (s *ItemService) CountArchivedByDestination(ctx context.Context) (map[string]int, error) {
	rows, err := s.queries.CountArchivedByDestination(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to count archived items by destination: %w", err)
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.Destination] = int(row.Count)
	}
	return counts, nil
}

func (s *ItemService) ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]Item, error) {
	items := make([]Item, 0, len(itemIDs))
	for _, itemID := range itemIDs {
		item, err := s.GetItem(ctx, itemID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				continue
			}
			return nil, fmt.Errorf("failed to get item %s: %w", itemID, err)
		}
		items = append(items, item)
	}

	return items, nil
}

func (s *ItemService) ListCopies(ctx context.Context, groupID *uuid.UUID) ([]Item, error) {
	if groupID == nil {
		return nil, nil
	}
	rows, err := s.queries.ListCopies(ctx, *groupID)
	if err != nil {
		return nil, fmt.Errorf("failed to list copies: %w", err)
	}
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = ItemFromRow(row.Item)
		items[i].Laundry.Threshold = items[i].EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
	}
	return items, nil
}

func GroupCopies(items []Item) []Item {
	reps := make(map[uuid.UUID]Item)
	counts := make(map[uuid.UUID]int)
	for _, item := range items {
		if item.GroupID == nil {
			continue
		}
		gid := *item.GroupID
		counts[gid]++
		if _, seen := reps[gid]; !seen || item.ID == gid {
			reps[gid] = item
		}
	}
	result := make([]Item, 0, len(items))
	emitted := make(map[uuid.UUID]bool)
	for _, item := range items {
		if item.GroupID == nil {
			result = append(result, item)
			continue
		}
		gid := *item.GroupID
		if emitted[gid] {
			continue
		}
		emitted[gid] = true
		rep := reps[gid]
		rep.CopyCount = counts[gid]
		result = append(result, rep)
	}
	return result
}

type UpdateItemInput struct {
	Name             string
	Description      string
	Category         string
	Brand            string
	Color            string
	ColorSwatch      string
	Size             ItemSize
	ImageURL         string
	Price            *Money
	Retailer         string
	SourceURL        string
	AccessoryType    string
	OuterwearType    string
	Formality        string
	Pattern          string
	Materials        []Material
	WashingDetails   string
	CareInstructions *[]carelabel.Instruction
	AcquiredOn       *time.Time
	LaundryThreshold *int
	OutdoorLayer     *bool
	Seasons          []string
}

func (s *ItemService) SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (Item, error) {
	row, err := s.queries.SetItemFavourite(ctx, db.SetItemFavouriteParams{ID: itemID, Favourite: favourite})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item favourite: %w", err)
	}
	return ItemFromRow(row), nil
}

func (s *ItemService) SetItemInWash(ctx context.Context, itemID uuid.UUID, inWash bool) (Item, error) {
	row, err := s.queries.SetItemInWash(ctx, db.SetItemInWashParams{ID: itemID, InWash: inWash})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item in wash: %w", err)
	}
	return ItemFromRow(row), nil
}

func (s *ItemService) SetItemDraft(ctx context.Context, itemID uuid.UUID, draft bool) (Item, error) {
	row, err := s.queries.SetItemDraft(ctx, db.SetItemDraftParams{ID: itemID, IsDraft: draft})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item draft: %w", err)
	}
	return ItemFromRow(row), nil
}

func (s *ItemService) PublishItem(ctx context.Context, itemID uuid.UUID) error {
	item, err := s.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	if item.Category == "" {
		return ErrInvalidItem
	}
	if _, err = s.SetItemDraft(ctx, itemID, false); err != nil {
		return err
	}
	s.queueEmbed(ctx, itemID)
	return nil
}

func (s *ItemService) UpdateItem(ctx context.Context, itemID uuid.UUID, input UpdateItemInput) (Item, error) {
	if input.Category != "Accessories" {
		input.AccessoryType = ""
	}
	if input.Category != "Outerwear" {
		input.OuterwearType = ""
	}
	formality, err := normalizeFormality(input.Formality)
	if err != nil {
		return Item{}, err
	}
	input.Formality = formality
	pattern, err := normalizePattern(input.Pattern)
	if err != nil {
		return Item{}, err
	}
	if pattern == "" {
		pattern = patterns.FromText(input.Color, input.Name)
	}
	input.Pattern = pattern
	materials, err := NormalizeMaterials(input.Materials)
	if err != nil {
		return Item{}, err
	}
	input.Materials = materials
	size, err := NormalizeItemSize(input.Category, input.Size)
	if err != nil {
		return Item{}, err
	}
	input.Size = size
	params, err := itemUpdateParams(itemID, input)
	if err != nil {
		return Item{}, err
	}
	if input.AcquiredOn != nil {
		if err := s.checkAcquiredBeforeLeft(ctx, itemID, *input.AcquiredOn); err != nil {
			return Item{}, err
		}
	}
	row, err := s.queries.UpdateItem(ctx, params)
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to update item: %w", err)
	}
	if input.ImageURL != "" {
		s.queueEmbed(ctx, itemID)
	}
	return ItemFromRow(row), nil
}

func (s *ItemService) checkAcquiredBeforeLeft(ctx context.Context, itemID uuid.UUID, acquiredOn time.Time) error {
	item, err := s.loadItem(ctx, itemID)
	if err != nil {
		return err
	}
	if item.Archived && item.Archive.LeftOn != nil && dateOnly(acquiredOn).After(dateOnly(*item.Archive.LeftOn)) {
		return ErrAcquiredAfterLeftOn
	}
	return nil
}

type ReplaceCoverInput struct {
	ItemID uuid.UUID
	Key    string
}

func (s *ItemService) ReplaceItemImage(ctx context.Context, userID, itemID uuid.UUID, imageData []byte) (Item, error) {
	if _, err := s.GetItem(ctx, itemID); err != nil {
		return Item{}, err
	}

	oriented, err := imageprocessing.ProcessImage(imageData)
	if err != nil {
		oriented = imageData
	}
	key, err := s.uploadFinalAnalyzedImage(ctx, finalImageInput{userID: userID, image: oriented, itemEdit: true})
	if err != nil {
		return Item{}, fmt.Errorf("failed to upload replacement image: %w", err)
	}

	if err := s.transactions.ReplaceCover(ctx, ReplaceCoverInput{ItemID: itemID, Key: key}); err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item image: %w", err)
	}
	s.queueEmbed(ctx, itemID)
	purgeOGCards(ctx, s.logger, s.ogCards, userID)

	return s.GetItem(ctx, itemID)
}

type CreateCloneInput struct {
	UserID     uuid.UUID
	SourceID   uuid.UUID
	GroupID    uuid.UUID
	LinkSource bool
	Item       CreateItemInput
}

func cloneName(anchor string, existing int) string {
	if existing <= 1 {
		return fmt.Sprintf("%s (copy)", anchor)
	}
	return fmt.Sprintf("%s (copy %d)", anchor, existing)
}

func (s *ItemService) CloneItem(ctx context.Context, userID, itemID uuid.UUID) (Item, error) {
	src, err := s.GetItem(ctx, itemID)
	if err != nil {
		return Item{}, err
	}

	groupID := src.ID
	linkSource := src.GroupID == nil
	if src.GroupID != nil {
		groupID = *src.GroupID
	}

	anchor := src.Name
	existing := 1
	if !linkSource {
		copies, err := s.ListCopies(ctx, &groupID)
		if err != nil {
			return Item{}, err
		}
		if len(copies) > 0 {
			anchor = copies[0].Name
			existing = len(copies)
		}
	}
	name := cloneName(anchor, existing)

	imageURL := src.ImageURL
	copiedKey := ""
	if srcKey, ok := strings.CutPrefix(src.ImageURL, imageProxyURL("")); ok && srcKey != "" {
		copiedKey, err = s.copyImage(ctx, userID, srcKey)
		if err != nil {
			return Item{}, err
		}
		imageURL = imageProxyURL(copiedKey)
	}

	clone, err := s.transactions.CreateClone(ctx, CreateCloneInput{
		UserID:     userID,
		SourceID:   src.ID,
		GroupID:    groupID,
		LinkSource: linkSource,
		Item: CreateItemInput{
			Name:             name,
			Description:      src.Description,
			Category:         src.Category,
			Brand:            src.Brand,
			Color:            src.Color,
			ColorSwatch:      src.ColorSwatch,
			Size:             src.Size,
			ImageURL:         imageURL,
			Price:            src.Price,
			Retailer:         src.Retailer,
			SourceURL:        src.SourceURL,
			AccessoryType:    src.AccessoryType,
			OuterwearType:    src.OuterwearType,
			Formality:        src.Formality,
			Pattern:          src.Pattern,
			Materials:        src.Materials,
			WashingDetails:   src.WashingDetails,
			CareInstructions: src.CareInstructions,
			LaundryThreshold: src.LaundryThreshold,
			OutdoorLayer:     src.OutdoorLayer,
			// Seasons describe the garment, so a copy keeps them; the star is a personal pick and isn't copied.
			Seasons: src.Seasons,
			GroupID: &groupID,
		},
	})
	if err != nil {
		if copiedKey != "" {
			_ = s.photos.DeleteImage(ctx, copiedKey)
		}
		return Item{}, fmt.Errorf("failed to create cloned item: %w", err)
	}

	return clone, nil
}

func (s *ItemService) copyImage(ctx context.Context, userID uuid.UUID, srcKey string) (string, error) {
	data, contentType, err := s.photos.GetImage(ctx, srcKey)
	if err != nil {
		return "", fmt.Errorf("failed to read image %s: %w", srcKey, err)
	}
	key := ItemImageKey(userID, path.Ext(srcKey))
	if err := s.photos.UploadImage(ctx, userID, data, key, contentType); err != nil {
		return "", fmt.Errorf("failed to copy image: %w", err)
	}
	return key, nil
}

func (s *ItemService) DeleteItem(ctx context.Context, itemID uuid.UUID) error {
	err := s.queries.DeleteItem(ctx, itemID)
	if err != nil {
		return fmt.Errorf("failed to delete item: %w", err)
	}

	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
