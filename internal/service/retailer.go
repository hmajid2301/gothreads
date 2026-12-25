package service

import (
	"context"
	"fmt"
)

func (s *ItemService) ListRetailers(ctx context.Context) ([]string, error) {
	retailers, err := s.queries.ListRetailers(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list retailers: %w", err)
	}
	return retailers, nil
}
