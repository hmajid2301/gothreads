package store

import (
	"context"
	"fmt"
	"strings"

	"gothreads/internal/store/db"
)

func (s *ItemTransactions) RecordReplacementImage(ctx context.Context, key string) error {
	if err := s.queries.RecordUploadObject(ctx, db.RecordUploadObjectParams{Key: key, Role: "replacement"}); err != nil {
		return fmt.Errorf("failed to record replacement image: %w", err)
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
