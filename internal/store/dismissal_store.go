package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/visual"
	"gothreads/internal/store/db"
)

type DismissalStore struct {
	queries *db.Queries
}

func NewDismissalStore(queries *db.Queries) *DismissalStore {
	return &DismissalStore{queries: queries}
}

func (s *DismissalStore) DismissDuplicate(ctx context.Context, in visual.DismissInput) error {
	if err := s.queries.DismissDuplicate(ctx, db.DismissDuplicateParams{ItemID: in.ItemID, OtherItemID: in.OtherItemID}); err != nil {
		return fmt.Errorf("failed to dismiss duplicate: %w", err)
	}
	return nil
}

func (s *DismissalStore) ListDismissedWith(ctx context.Context, itemID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.queries.ListDismissedWith(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list dismissed duplicates: %w", err)
	}
	return ids, nil
}
