package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/store/db"
)

type OutfitQueries interface {
	CreateOutfit(context.Context, db.CreateOutfitParams) (db.CreateOutfitRow, error)
	FindOutfitWithItems(context.Context, db.FindOutfitWithItemsParams) (db.Outfit, error)
	ListOutfits(context.Context, db.ListOutfitsParams) ([]db.Outfit, error)
	ListOutfitCollections(context.Context) ([]db.ListOutfitCollectionsRow, error)
	ListSuggestionLooks(context.Context, db.ListSuggestionLooksParams) ([]db.ListSuggestionLooksRow, error)
	HasOutfits(context.Context) (bool, error)
	ListOutfitsForItem(context.Context, uuid.UUID) ([]db.Outfit, error)
	SetOutfitFavourite(context.Context, db.SetOutfitFavouriteParams) (db.Outfit, error)
	ListTagCounts(context.Context) ([]db.ListTagCountsRow, error)
	ListOutfitTags(context.Context, []uuid.UUID) ([]db.ListOutfitTagsRow, error)
	GetOutfit(context.Context, uuid.UUID) (db.Outfit, error)
	SetOutfitManualRating(context.Context, db.SetOutfitManualRatingParams) (int64, error)
	DeleteUnwornOutfit(context.Context, uuid.UUID) (int64, error)
	OutfitHasWornDays(context.Context, uuid.UUID) (bool, error)
	OutfitExists(context.Context, uuid.UUID) (bool, error)
	SaveOutfit(context.Context, db.SaveOutfitParams) (db.Outfit, error)
	UnsaveOutfit(context.Context, uuid.UUID) (db.Outfit, error)
	ListUnsavedOutfitDays(context.Context) ([]db.ListUnsavedOutfitDaysRow, error)
	ListDraftOutfits(context.Context, int32) ([]db.Outfit, error)
	DeleteOutfitDraft(context.Context, uuid.UUID) (int64, error)
	UpdateOutfit(context.Context, db.UpdateOutfitParams) (db.UpdateOutfitRow, error)
	GetOutfitItems(context.Context, uuid.UUID) ([]db.GetOutfitItemsRow, error)
	GetOutfitWearStats(context.Context, uuid.UUID) (db.GetOutfitWearStatsRow, error)
	ListOutfitWornDates(context.Context, uuid.UUID) ([]pgtype.Date, error)
	ListOutfitOccasionCounts(context.Context, uuid.UUID) ([]db.ListOutfitOccasionCountsRow, error)
	ListOutfitWearStats(context.Context) ([]db.ListOutfitWearStatsRow, error)
	CreateOutfitPhoto(context.Context, db.CreateOutfitPhotoParams) (db.CreateOutfitPhotoRow, error)
	ListOutfitPhotos(context.Context, uuid.UUID) ([]db.ListOutfitPhotosRow, error)
	DeleteOutfitPhoto(context.Context, db.DeleteOutfitPhotoParams) (string, error)
	LatestOutfitPhoto(context.Context, uuid.UUID) (string, error)
	ListOutfitItemsByOutfit(context.Context, []uuid.UUID) ([]db.ListOutfitItemsByOutfitRow, error)
	ListBuilderGopherItems(context.Context, db.ListBuilderGopherItemsParams) ([]db.ListBuilderGopherItemsRow, error)
	ListItemPhotosByOutfit(context.Context, uuid.UUID) ([]db.ListItemPhotosByOutfitRow, error)
	LatestOutfitPhotos(context.Context, []uuid.UUID) ([]db.LatestOutfitPhotosRow, error)
	SearchOutfits(context.Context, db.SearchOutfitsParams) ([]db.Outfit, error)
}

type OutfitDraftWriter interface {
	UpdateOutfitDraft(context.Context, db.UpdateOutfitParams) (db.UpdateOutfitRow, error)
}

type OutfitWornSync struct {
	PreviousItemIDs []uuid.UUID
	Days            []time.Time
}

type RestoreOutfitItemsInput struct {
	OutfitID uuid.UUID
	ItemIDs  []uuid.UUID
}

type OutfitEditor interface {
	EditOutfit(context.Context, db.UpdateOutfitParams) (db.UpdateOutfitRow, OutfitWornSync, error)
	RestoreOutfitItems(context.Context, RestoreOutfitItemsInput) (OutfitWornSync, error)
}

type OutfitEdit struct {
	Outfit          Outfit
	WornDays        []time.Time
	PreviousItemIDs []uuid.UUID
}

type FindOutfitWithItemsInput struct {
	UserID    uuid.UUID
	ExcludeID uuid.UUID
	ItemIDs   []uuid.UUID
}

func (s *OutfitService) FindOutfitWithItems(ctx context.Context, in FindOutfitWithItemsInput) (Outfit, error) {
	if len(in.ItemIDs) == 0 {
		return Outfit{}, ErrNotFound
	}
	row, err := s.queries.FindOutfitWithItems(ctx, db.FindOutfitWithItemsParams{
		UserID: in.UserID, ExcludeID: in.ExcludeID, ItemIds: in.ItemIDs,
	})
	if isRowNotFound(err) {
		return Outfit{}, ErrNotFound
	}
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to find outfit with items: %w", err)
	}
	return outfitFromRow(row), nil
}

func (s *OutfitService) reusableOutfit(ctx context.Context, in FindOutfitWithItemsInput) (Outfit, error) {
	match, err := s.FindOutfitWithItems(ctx, in)
	if err != nil {
		return Outfit{}, err
	}
	outfit, err := s.GetOutfit(ctx, match.ID)
	if err != nil {
		return Outfit{}, err
	}
	outfit.Reused = true
	return outfit, nil
}

func outfitFromRow(row db.Outfit) Outfit {
	outfit := Outfit{
		ID:          row.ID,
		Name:        row.Name,
		Description: rowString(row.Description),
		Favourite:   row.Favourite,
		IsDraft:     row.IsDraft,
		Unsaved:     !row.Saved,
		Seasons:     NormalizeSeasons(row.Seasons),
		CreatedAt:   rowTimestamp(row.CreatedAt),
	}
	if row.ManualRating != nil {
		score := int(*row.ManualRating)
		outfit.ManualRating = &score
	}
	return outfit
}

func nonNilTags(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

func (s *OutfitService) listOutfitTags(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]string, error) {
	rows, err := s.queries.ListOutfitTags(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit tags: %w", err)
	}
	tags := make(map[uuid.UUID][]string, len(ids))
	for _, row := range rows {
		tags[row.OutfitID] = append(tags[row.OutfitID], row.Tag)
	}
	return tags, nil
}

func (s *OutfitService) outfitWithTags(ctx context.Context, row db.Outfit) (Outfit, error) {
	tags, err := s.listOutfitTags(ctx, []uuid.UUID{row.ID})
	if err != nil {
		return Outfit{}, err
	}
	outfit := outfitFromRow(row)
	outfit.Tags = tags[row.ID]
	return outfit, nil
}

func (s *OutfitService) getOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]Item, error) {
	rows, err := s.queries.GetOutfitItems(ctx, outfitID)
	if err != nil {
		return nil, err
	}
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = ItemFromRow(row.Item)
		items[i].Laundry.Threshold = items[i].EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
		items[i].Laundry.LastWorn = row.LastWornOn.Time
	}
	photos, err := s.queries.ListItemPhotosByOutfit(ctx, outfitID)
	if err != nil {
		return nil, err
	}
	if len(photos) > 0 {
		byItem := make(map[uuid.UUID][]ItemPhoto, len(items))
		for _, photo := range photos {
			byItem[photo.ItemID] = append(byItem[photo.ItemID], ItemPhoto{ID: photo.ID, ImageURL: photo.ImageUrl})
		}
		for i := range items {
			items[i].Photos = byItem[items[i].ID]
		}
	}
	return items, nil
}

func (s *OutfitService) getOutfitCover(ctx context.Context, outfitID uuid.UUID) (string, error) {
	url, err := s.queries.LatestOutfitPhoto(ctx, outfitID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return url, err
}

func (s *OutfitService) hydrateOutfits(ctx context.Context, rows []db.Outfit) ([]Outfit, error) {
	if len(rows) == 0 {
		return []Outfit{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	tags, err := s.listOutfitTags(ctx, ids)
	if err != nil {
		return nil, err
	}
	items, err := s.listItemsByOutfit(ctx, ids)
	if err != nil {
		return nil, err
	}
	coverRows, err := s.queries.LatestOutfitPhotos(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit covers: %w", err)
	}
	covers := make(map[uuid.UUID]string, len(coverRows))
	for _, row := range coverRows {
		covers[row.OutfitID] = row.ImageUrl
	}

	outfits := make([]Outfit, len(rows))
	for i, row := range rows {
		o := outfitFromRow(row)
		o.Tags = tags[row.ID]
		o.Items = itemsFor(items, row.ID)
		o.Archived = outfitArchived(itemsFor(items, row.ID))
		o.Cover = covers[row.ID]
		outfits[i] = o
	}
	return outfits, nil
}

func (s *OutfitService) listItemsByOutfit(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Item, error) {
	rows, err := s.queries.ListOutfitItemsByOutfit(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit items: %w", err)
	}
	items := make(map[uuid.UUID][]Item, len(ids))
	for _, row := range rows {
		item := ItemFromRow(row.Item)
		item.Laundry.Threshold = item.EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
		item.Laundry.LastWorn = row.LastWornOn.Time
		items[row.OutfitID] = append(items[row.OutfitID], item)
	}
	return items, nil
}

func itemsFor(items map[uuid.UUID][]Item, outfitID uuid.UUID) []Item {
	if got := items[outfitID]; got != nil {
		return got
	}
	return []Item{}
}

func outfitArchived(items []Item) bool {
	for _, item := range items {
		if item.Archived {
			return true
		}
	}
	return false
}

func OutfitFormality(items []Item) string {
	best, bestRank := "", -1
	for _, item := range items {
		if rank, ok := FormalityRank(item.Formality); ok && rank > bestRank {
			best, bestRank = item.Formality, rank
		}
	}
	return best
}
