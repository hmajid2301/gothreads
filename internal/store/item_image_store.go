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
		if err := adoptItemImage(ctx, q, input.Key); err != nil {
			return err
		}
		oldURL, err := q.SetItemImage(ctx, db.SetItemImageParams{ID: input.ItemID, ImageUrl: fmt.Sprintf("%s%s", imageProxyPrefix, input.Key)})
		if err != nil {
			return mapNotFound(err)
		}
		if oldURL == nil {
			return nil
		}
		return retireItemImage(ctx, q, *oldURL)
	})
	if err != nil {
		return fmt.Errorf("failed to replace item cover: %w", err)
	}
	return nil
}

func adoptItemImage(ctx context.Context, q *db.Queries, key string) error {
	n, err := q.AdoptReplacementImage(ctx, key)
	if err != nil {
		return fmt.Errorf("failed to adopt item image: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("failed to adopt unavailable item image %s", key)
	}
	return nil
}

func retireItemImage(ctx context.Context, q *db.Queries, url string) error {
	key, ok := strings.CutPrefix(url, imageProxyPrefix)
	if !ok || key == "" {
		return nil
	}
	if err := q.RetireItemImage(ctx, key); err != nil {
		return fmt.Errorf("failed to retire item image: %w", err)
	}
	return nil
}
