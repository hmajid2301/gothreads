package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/colours"
)

var ErrSwatchUnavailable = errors.New("swatch suggestion unavailable")

type SwatchSuggester interface {
	SuggestSwatch(ctx context.Context, in ai.SwatchInput) (string, error)
}

func (s *ItemService) SuggestSwatch(ctx context.Context, itemID uuid.UUID) (string, error) {
	item, err := s.GetItem(ctx, itemID)
	if err != nil {
		return "", err
	}
	if item.UserID != identity.GetFromContext(ctx).UserID {
		return "", ErrItemNotFound
	}
	if swatch := colours.Match(item.Color); swatch != "" {
		return swatch, nil
	}
	if s.swatches == nil {
		return "", ErrSwatchUnavailable
	}

	visionCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var batch aiPhotoBatch
	if !batch.appendImage(visionCtx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(item, item.UserID), Label: "Item cover"}) {
		return "", ErrSwatchUnavailable
	}
	swatch, err := s.swatches.SuggestSwatch(visionCtx, ai.SwatchInput{Name: item.Name, Color: item.Color, Photo: batch.photos[0]})
	if err != nil {
		return "", fmt.Errorf("failed to suggest swatch: %w: %w", ErrSwatchUnavailable, err)
	}
	return swatch, nil
}
