package service

import (
	"context"
	"errors"
	"fmt"
)

var ErrRequestReplayed = errors.New("request already handled")

type IdempotencyStore interface {
	PruneIdempotencyKeys(ctx context.Context) (int64, error)
}

type IdempotencyService struct {
	store IdempotencyStore
}

func NewIdempotencyService(store IdempotencyStore) *IdempotencyService {
	return &IdempotencyService{store: store}
}

func (s *IdempotencyService) Prune(ctx context.Context) (int64, error) {
	n, err := s.store.PruneIdempotencyKeys(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to prune idempotency keys: %w", err)
	}
	return n, nil
}
