package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/patterns"
	"gothreads/internal/store/db"
)

var (
	ErrInvalidPattern     = errors.New("invalid pattern")
	ErrPatternUnavailable = errors.New("pattern suggestion unavailable")
)

var Patterns = func() []Option {
	out := make([]Option, len(patterns.Values))
	for i, v := range patterns.Values {
		out[i] = Option{Value: v, Label: patterns.Label(v)}
	}
	return out
}()

func PatternLabel(v string) string {
	return patterns.Label(v)
}

func ParsePattern(raw string) (string, bool) {
	return patterns.Parse(raw)
}

func normalizePattern(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	v, ok := ParsePattern(raw)
	if !ok {
		return "", ErrInvalidPattern
	}
	return v, nil
}

type PatternSuggester interface {
	SuggestPattern(ctx context.Context, in ai.PatternInput) (string, error)
}

func (s *ItemService) SuggestPattern(ctx context.Context, itemID uuid.UUID) (string, error) {
	item, err := s.GetItem(ctx, itemID)
	if err != nil {
		return "", err
	}
	if item.UserID != identity.GetFromContext(ctx).UserID {
		return "", ErrItemNotFound
	}
	if s.patterns == nil {
		return "", ErrPatternUnavailable
	}

	visionCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var batch aiPhotoBatch
	if !batch.appendImage(visionCtx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(item, item.UserID), Label: "Item cover"}) {
		return "", ErrPatternUnavailable
	}
	value, err := s.patterns.SuggestPattern(visionCtx, ai.PatternInput{Name: item.Name, Color: item.Color, Photo: batch.photos[0]})
	if err != nil {
		return "", fmt.Errorf("failed to suggest pattern: %w: %w", ErrPatternUnavailable, err)
	}
	value, ok := ParsePattern(value)
	if !ok {
		return "", ErrPatternUnavailable
	}
	return value, nil
}

func (s *ItemService) SetItemPattern(ctx context.Context, itemID uuid.UUID, value string) (Item, error) {
	value, err := normalizePattern(value)
	if err != nil {
		return Item{}, err
	}
	row, err := s.queries.SetItemPattern(ctx, db.SetItemPatternParams{ID: itemID, Pattern: optionalStringParam(value)})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item pattern: %w", err)
	}
	return ItemFromRow(row), nil
}
