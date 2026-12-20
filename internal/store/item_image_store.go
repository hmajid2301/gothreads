package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *ItemTransactions) RecordReplacementImage(ctx context.Context, key string) error {
	if err := s.queries.RecordUploadObject(ctx, db.RecordUploadObjectParams{Key: key, Role: "replacement"}); err != nil {
		return fmt.Errorf("failed to record replacement image: %w", err)
	}
	return nil
}

func (s *ItemTransactions) ReplaceCover(ctx context.Context, input service.ReplaceCoverInput) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockItemForPhoto(ctx, input.ItemID); err != nil {
			return mapNotFound(err)
		}
		n, err := q.AdoptReplacementImage(ctx, input.Key)
		if err != nil {
			return fmt.Errorf("failed to adopt replacement image: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("failed to adopt unavailable replacement image %s", input.Key)
		}
		oldURL, err := q.SetItemImage(ctx, db.SetItemImageParams{ID: input.ItemID, ImageUrl: fmt.Sprintf("%s%s", imageProxyPrefix, input.Key)})
		if err != nil {
			return mapNotFound(err)
		}
		if oldURL != nil {
			if oldKey, ok := strings.CutPrefix(*oldURL, imageProxyPrefix); ok && oldKey != "" {
				if err := q.RetireItemImage(ctx, oldKey); err != nil {
					return fmt.Errorf("failed to retire previous image: %w", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to replace item cover: %w", err)
	}
	return nil
}
