package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/store/db"
)

type OutfitQueries interface {
	CreateOutfit(context.Context, db.CreateOutfitParams) (db.CreateOutfitRow, error)
	ListOutfits(context.Context, db.ListOutfitsParams) ([]db.Outfit, error)
	ListOutfitsForItem(context.Context, uuid.UUID) ([]db.Outfit, error)
	SetOutfitFavourite(context.Context, db.SetOutfitFavouriteParams) (db.Outfit, error)
	ListTagCounts(context.Context) ([]db.ListTagCountsRow, error)
	ListOutfitTags(context.Context, []uuid.UUID) ([]db.ListOutfitTagsRow, error)
	GetOutfit(context.Context, uuid.UUID) (db.Outfit, error)
	DeleteOutfit(context.Context, uuid.UUID) error
	ListDraftOutfits(context.Context, int32) ([]db.Outfit, error)
	DeleteOutfitDraft(context.Context, uuid.UUID) (int64, error)
	UpdateOutfit(context.Context, db.UpdateOutfitParams) (db.UpdateOutfitRow, error)
	GetOutfitItems(context.Context, uuid.UUID) ([]db.Item, error)
	GetOutfitWearStats(context.Context, uuid.UUID) (db.GetOutfitWearStatsRow, error)
	ListOutfitOccasionCounts(context.Context, uuid.UUID) ([]db.ListOutfitOccasionCountsRow, error)
	ListOutfitWearStats(context.Context) ([]db.ListOutfitWearStatsRow, error)
	CreateOutfitPhoto(context.Context, db.CreateOutfitPhotoParams) (db.CreateOutfitPhotoRow, error)
	ListOutfitPhotos(context.Context, uuid.UUID) ([]db.ListOutfitPhotosRow, error)
	DeleteOutfitPhoto(context.Context, db.DeleteOutfitPhotoParams) (string, error)
	LatestOutfitPhoto(context.Context, uuid.UUID) (string, error)
	SearchOutfits(context.Context, db.SearchOutfitsParams) ([]db.Outfit, error)
}

type OutfitDraftWriter interface {
	UpdateOutfitDraft(context.Context, db.UpdateOutfitParams) (db.UpdateOutfitRow, error)
}

func outfitFromRow(row db.Outfit) Outfit {
	return Outfit{
		ID:          row.ID,
		Name:        row.Name,
		Description: rowString(row.Description),
		Favourite:   row.Favourite,
		IsDraft:     row.IsDraft,
		Seasons:     NormalizeSeasons(row.Seasons),
		CreatedAt:   rowTimestamp(row.CreatedAt),
	}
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
		items[i] = ItemFromRow(row)
		if row.LaundryThreshold != nil {
			items[i].Laundry.Threshold = int(*row.LaundryThreshold)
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
