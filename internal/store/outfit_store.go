package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type OutfitStore struct {
	queries *db.Queries
}

func NewOutfitStore(queries *db.Queries) *OutfitStore {
	return &OutfitStore{queries: queries}
}

func (s *OutfitStore) CreateOutfit(ctx context.Context, params service.CreateOutfitParams) (service.Outfit, error) {
	outfit, err := s.queries.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID:      params.UserID,
		Name:        params.Name,
		Description: firstNonEmptyPtr(params.Description),
		Tags:        nonNilTags(params.Tags),
		Seasons:     service.NormalizeSeasons(params.Seasons),
		IsDraft:     params.IsDraft,
	})
	if err != nil {
		return service.Outfit{}, err
	}
	out := toOutfit(db.Outfit(outfit))
	out.Tags = sortedTags(params.Tags)
	return out, nil
}

func (s *OutfitStore) ListOutfits(ctx context.Context, filter service.OutfitFilter) ([]service.Outfit, error) {
	outfits, err := s.queries.ListOutfits(ctx, db.ListOutfitsParams{
		Tag: firstNonEmptyPtr(filter.Tag), Favourite: filter.Favourite, Season: firstNonEmptyPtr(filter.Season),
	})
	if err != nil {
		return nil, err
	}

	out := make([]service.Outfit, len(outfits))
	ids := make([]uuid.UUID, len(outfits))
	for i, o := range outfits {
		out[i] = toOutfit(o)
		ids[i] = o.ID
	}
	tags, err := s.listTags(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Tags = tags[out[i].ID]
	}
	return out, nil
}

func (s *OutfitStore) GetOutfit(ctx context.Context, id uuid.UUID) (service.Outfit, error) {
	outfit, err := s.queries.GetOutfit(ctx, id)
	if err != nil {
		return service.Outfit{}, mapNotFound(err)
	}
	out := toOutfit(outfit)
	tags, err := s.listTags(ctx, []uuid.UUID{id})
	if err != nil {
		return service.Outfit{}, err
	}
	out.Tags = tags[id]
	return out, nil
}

func (s *OutfitStore) ListTagCounts(ctx context.Context) ([]service.TagCount, error) {
	rows, err := s.queries.ListTagCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list tag counts: %w", err)
	}
	out := make([]service.TagCount, len(rows))
	for i, r := range rows {
		out[i] = service.TagCount{Tag: r.Tag, N: int(r.N)}
	}
	return out, nil
}

func nonNilTags(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

func sortedTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	return slices.Sorted(slices.Values(tags))
}

func (s *OutfitStore) listTags(ctx context.Context, outfitIDs []uuid.UUID) (map[uuid.UUID][]string, error) {
	rows, err := s.queries.ListOutfitTags(ctx, outfitIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit tags: %w", err)
	}
	out := make(map[uuid.UUID][]string, len(outfitIDs))
	for _, r := range rows {
		out[r.OutfitID] = append(out[r.OutfitID], r.Tag)
	}
	return out, nil
}

func (s *OutfitStore) ListDraftOutfits(ctx context.Context, limit int32) ([]service.Outfit, error) {
	rows, err := s.queries.ListDraftOutfits(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list draft outfits: %w", err)
	}
	out := make([]service.Outfit, len(rows))
	ids := make([]uuid.UUID, len(rows))
	for i, o := range rows {
		out[i] = toOutfit(o)
		ids[i] = o.ID
	}
	tags, err := s.listTags(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Tags = tags[out[i].ID]
	}
	return out, nil
}

func (s *OutfitStore) DeleteOutfitDraft(ctx context.Context, id uuid.UUID) error {
	n, err := s.queries.DeleteOutfitDraft(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete outfit draft: %w", err)
	}
	if n == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *OutfitStore) DeleteOutfit(ctx context.Context, id uuid.UUID) error {
	return mapNotFound(s.queries.DeleteOutfit(ctx, id))
}

func (s *OutfitStore) AddItemToOutfit(ctx context.Context, params service.AddItemToOutfitParams) error {
	arg := db.AddItemToOutfitParams{OutfitID: params.OutfitID, ItemID: params.ItemID, Position: params.Position}
	return s.queries.AddItemToOutfit(ctx, arg)
}

func (s *OutfitStore) GetOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]service.Item, error) {
	items, err := s.queries.GetOutfitItems(ctx, outfitID)
	if err != nil {
		return nil, err
	}
	out := make([]service.Item, len(items))
	for i, item := range items {
		out[i] = service.ItemFromRow(item)
	}
	return out, nil
}

func (s *OutfitStore) UpdateOutfit(ctx context.Context, params service.UpdateOutfitParams) (service.Outfit, error) {
	positions := params.Positions
	if len(positions) != len(params.ItemIDs) {
		positions = make([]int32, len(params.ItemIDs))
		for i := range positions {
			positions[i] = int32(i)
		}
	}

	row, err := s.queries.UpdateOutfit(ctx, db.UpdateOutfitParams{
		ID:          params.ID,
		Name:        params.Name,
		Description: firstNonEmptyPtr(params.Description),
		ItemIds:     params.ItemIDs,
		Positions:   positions,
		Tags:        nonNilTags(params.Tags),
		Seasons:     service.NormalizeSeasons(params.Seasons),
		OnlyDraft:   params.OnlyDraft,
		Publish:     params.Publish,
	})
	if err != nil {
		return service.Outfit{}, mapNotFound(err)
	}
	out := toOutfit(db.Outfit(row))
	out.Tags = sortedTags(params.Tags)
	return out, nil
}

func (s *OutfitStore) SetOutfitFavourite(ctx context.Context, outfitID uuid.UUID, favourite bool) (service.Outfit, error) {
	row, err := s.queries.SetOutfitFavourite(ctx, db.SetOutfitFavouriteParams{ID: outfitID, Favourite: favourite})
	if err != nil {
		return service.Outfit{}, mapNotFound(err)
	}
	out := toOutfit(row)
	tags, err := s.listTags(ctx, []uuid.UUID{row.ID})
	if err != nil {
		return service.Outfit{}, err
	}
	out.Tags = tags[row.ID]
	return out, nil
}

func (s *OutfitStore) CreateOutfitPhoto(ctx context.Context, params service.CreateOutfitPhotoParams) (service.OutfitPhoto, error) {
	arg := db.CreateOutfitPhotoParams{OutfitID: params.OutfitID, ImageUrl: params.ImageURL}
	row, err := s.queries.CreateOutfitPhoto(ctx, arg)
	if err != nil {
		return service.OutfitPhoto{}, mapNotFound(err)
	}
	photo := service.OutfitPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: timeFromTimestamptz(row.CreatedAt)}
	return photo, nil
}

func (s *OutfitStore) ListOutfitPhotos(ctx context.Context, outfitID uuid.UUID) ([]service.OutfitPhoto, error) {
	rows, err := s.queries.ListOutfitPhotos(ctx, outfitID)
	if err != nil {
		return nil, err
	}
	out := make([]service.OutfitPhoto, len(rows))
	for i, r := range rows {
		photo := service.OutfitPhoto{ID: r.ID, ImageURL: r.ImageUrl, CreatedAt: timeFromTimestamptz(r.CreatedAt)}
		out[i] = photo
	}
	return out, nil
}

func (s *OutfitStore) DeleteOutfitPhoto(ctx context.Context, outfitID, photoID uuid.UUID) (string, error) {
	arg := db.DeleteOutfitPhotoParams{ID: photoID, OutfitID: outfitID}
	imageURL, err := s.queries.DeleteOutfitPhoto(ctx, arg)
	if err != nil {
		return "", mapNotFound(err)
	}
	return imageURL, nil
}

func (s *OutfitStore) GetOutfitCover(ctx context.Context, outfitID uuid.UUID) (string, error) {
	imageURL, err := s.queries.LatestOutfitPhoto(ctx, outfitID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return imageURL, nil
}

func (s *OutfitStore) GetOutfitWearStats(ctx context.Context, outfitID uuid.UUID) (int, time.Time, error) {
	row, err := s.queries.GetOutfitWearStats(ctx, outfitID)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("failed to get outfit wear stats: %w", err)
	}
	return int(row.WornCount), row.LastWorn.Time, nil
}
