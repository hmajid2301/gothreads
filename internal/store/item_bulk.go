package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ItemBulkStore struct {
	queries *db.Queries
}

func NewItemBulkStore(queries *db.Queries) *ItemBulkStore {
	return &ItemBulkStore{queries: queries}
}

func (s *ItemBulkStore) BulkUpdateItems(ctx context.Context, in service.BulkItemsInput) (service.BulkResult, error) {
	q, ids := s.queries, in.IDs
	var (
		n   int64
		err error
	)
	switch in.Action {
	case service.BulkFavourite, service.BulkUnfavourite:
		n, err = q.BulkSetItemFavourite(ctx, db.BulkSetItemFavouriteParams{Ids: ids, Favourite: in.Action == service.BulkFavourite})
	case service.BulkArchive:
		archived, err := q.BulkArchiveItems(ctx, db.BulkArchiveItemsParams{
			Ids: ids, Destination: optionalString(in.Destination), Why: optionalString(in.Why),
			LeftOn: pgtype.Date{Time: in.LeftOn, Valid: true},
		})
		if err != nil {
			return service.BulkResult{}, fmt.Errorf("failed to bulk archive items: %w", err)
		}
		return service.BulkResult{Count: len(archived), ArchivedIDs: archived}, nil
	case service.BulkUnarchive:
		n, err = q.BulkUnarchiveItems(ctx, ids)
	case service.BulkWashed:
		n, err = q.BulkMarkItemsWashed(ctx, db.BulkMarkItemsWashedParams{Ids: ids, WashedOn: pgtype.Date{Time: in.WashedOn, Valid: true}})
	case service.BulkInWash:
		n, err = q.BulkSetItemsInWash(ctx, ids)
	case service.BulkAddSeasons:
		n, err = q.BulkAddItemSeasons(ctx, db.BulkAddItemSeasonsParams{Ids: ids, Seasons: in.Seasons})
	case service.BulkRemoveSeasons:
		n, err = q.BulkRemoveItemSeasons(ctx, db.BulkRemoveItemSeasonsParams{Ids: ids, Seasons: in.Seasons})
	case service.BulkSetCategory:
		systems := make([]string, 0, len(service.CategorySizeSystems[in.Category]))
		for _, sys := range service.CategorySizeSystems[in.Category] {
			systems = append(systems, string(sys))
		}
		n, err = q.BulkSetItemCategory(ctx, db.BulkSetItemCategoryParams{Ids: ids, Category: in.Category, Systems: systems})
	case service.BulkSetFormality:
		var formality *string
		if in.Formality != "" {
			formality = &in.Formality
		}
		n, err = q.BulkSetItemFormality(ctx, db.BulkSetItemFormalityParams{Ids: ids, Formality: formality})
	case service.BulkSetPattern:
		var pattern *string
		if in.Pattern != "" {
			pattern = &in.Pattern
		}
		n, err = q.BulkSetItemPattern(ctx, db.BulkSetItemPatternParams{Ids: ids, Pattern: pattern})
	case service.BulkDelete:
		n, err = q.BulkDeleteItems(ctx, ids)
	case service.BulkAddToCollection:
		n, err = q.AddCollectionItems(ctx, db.AddCollectionItemsParams{CollectionID: in.CollectionID, ItemIds: ids})
	default:
		return service.BulkResult{}, fmt.Errorf("failed to bulk update items: %w", service.ErrInvalidBulkEdit)
	}
	if err != nil {
		return service.BulkResult{}, fmt.Errorf("failed to bulk update items: %w", err)
	}
	return service.BulkResult{Count: int(n)}, nil
}
