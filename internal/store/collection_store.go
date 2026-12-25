package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

const collectionNameIndex = "collections_user_name_idx"

type CollectionStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewCollectionStore(pool *pgxpool.Pool) *CollectionStore {
	return &CollectionStore{pool: pool, queries: db.New(pool)}
}

func (s *CollectionStore) ListCollections(ctx context.Context, season string) ([]service.Collection, error) {
	rows, err := s.queries.ListCollections(ctx, firstNonEmptyPtr(season))
	if err != nil {
		return nil, fmt.Errorf("failed to list collections: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.Collection.ID)
	}
	itemRows, err := s.queries.ListCollectionPreviewItems(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list collection preview items: %w", err)
	}
	itemsByCollection := make(map[uuid.UUID][]service.Item, len(rows))
	for _, r := range itemRows {
		itemsByCollection[r.CollectionID] = append(itemsByCollection[r.CollectionID], service.Item{
			ID: r.ID, Name: r.Name, Category: r.Category, ImageURL: ptrToString(r.ImageUrl),
			Color: ptrToString(r.Color), ColorSwatch: ptrToString(r.ColorSwatch), OuterwearType: ptrToString(r.OuterwearType),
			WearCount: int(r.WearCount), CreatedAt: timeFromTimestamptz(r.CreatedAt),
		})
	}

	out := make([]service.Collection, 0, len(rows))
	for _, row := range rows {
		c := toCollection(row.Collection)
		c.Active, c.Items = int(row.ActiveCount), itemsByCollection[c.ID]
		out = append(out, c)
	}
	return out, nil
}

func (s *CollectionStore) GetCollection(ctx context.Context, id uuid.UUID) (service.Collection, error) {
	row, err := s.queries.GetCollection(ctx, id)
	if err != nil {
		return service.Collection{}, fmt.Errorf("failed to get collection: %w", mapCollectionErr(err))
	}
	return toCollection(row), nil
}

func (s *CollectionStore) CreateCollection(ctx context.Context, in service.CollectionWrite) (service.Collection, error) {
	var row db.Collection
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		var err error
		row, err = q.CreateCollection(ctx, db.CreateCollectionParams{
			UserID: in.UserID, Name: in.Name, Description: in.Description,
			Season: firstNonEmptyPtr(in.Season), TargetCount: int32Ptr(in.Target),
		})
		if err != nil {
			return err
		}
		if len(in.ItemIDs) == 0 {
			return nil
		}
		_, err = q.AddCollectionItems(ctx, db.AddCollectionItemsParams{CollectionID: row.ID, ItemIds: in.ItemIDs})
		return err
	})
	if err != nil {
		return service.Collection{}, fmt.Errorf("failed to create collection: %w", mapCollectionErr(err))
	}
	return toCollection(row), nil
}

func (s *CollectionStore) UpdateCollection(ctx context.Context, in service.CollectionWrite) (service.Collection, error) {
	row, err := s.queries.UpdateCollection(ctx, db.UpdateCollectionParams{
		ID: in.ID, Name: in.Name, Description: in.Description,
		Season: firstNonEmptyPtr(in.Season), TargetCount: int32Ptr(in.Target),
	})
	if err != nil {
		return service.Collection{}, fmt.Errorf("failed to update collection: %w", mapCollectionErr(err))
	}
	return toCollection(row), nil
}

func (s *CollectionStore) DeleteCollection(ctx context.Context, id uuid.UUID) error {
	n, err := s.queries.DeleteCollection(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete collection: %w", err)
	}
	if n == 0 {
		return service.ErrCollectionNotFound
	}
	return nil
}

func (s *CollectionStore) AddCollectionItems(ctx context.Context, id uuid.UUID, itemIDs []uuid.UUID) (int, error) {
	n, err := s.queries.AddCollectionItems(ctx, db.AddCollectionItemsParams{CollectionID: id, ItemIds: itemIDs})
	if err != nil {
		return 0, fmt.Errorf("failed to add collection items: %w", mapCollectionErr(err))
	}
	return int(n), nil
}

func (s *CollectionStore) RemoveCollectionItem(ctx context.Context, id, itemID uuid.UUID) error {
	if _, err := s.queries.RemoveCollectionItem(ctx, db.RemoveCollectionItemParams{CollectionID: id, ItemID: itemID}); err != nil {
		return fmt.Errorf("failed to remove collection item: %w", err)
	}
	return nil
}

func (s *CollectionStore) ListCollectionsForItem(ctx context.Context, itemID uuid.UUID) ([]service.CollectionMembership, error) {
	rows, err := s.queries.ListCollectionsForItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list collections for item: %w", err)
	}
	out := make([]service.CollectionMembership, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.CollectionMembership{Collection: toCollection(row.Collection), Member: row.IsMember})
	}
	return out, nil
}

func (s *CollectionStore) ListCollectionItemIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.queries.ListCollectionItemIDs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to list collection item ids: %w", err)
	}
	return ids, nil
}

func (s *CollectionStore) ListTripItemIDs(ctx context.Context, tripID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.queries.ListTripItemIDs(ctx, tripID)
	if err != nil {
		return nil, fmt.Errorf("failed to list trip items: %w", err)
	}
	return ids, nil
}

func toCollection(row db.Collection) service.Collection {
	return service.Collection{
		ID:          row.ID,
		Name:        row.Name,
		Description: row.Description,
		Season:      ptrToString(row.Season),
		Target:      intFromInt32Ptr(row.TargetCount),
		CreatedAt:   timeFromTimestamptz(row.CreatedAt),
	}
}

func mapCollectionErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == collectionNameIndex {
		return service.ErrCollectionNameTaken
	}
	if errors.Is(err, pgx.ErrNoRows) || isRLSViolation(err) {
		return service.ErrCollectionNotFound
	}
	return err
}

func int32Ptr(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(*n) //nolint:gosec // bounded by service.MaxCollectionTarget
	return &v
}
