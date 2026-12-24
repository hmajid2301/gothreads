package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/formality"
	"gothreads/internal/store/db"
)

var (
	ErrInvalidFormality     = errors.New("invalid formality")
	ErrFormalityUnavailable = errors.New("formality suggestion unavailable")
)

type Option struct {
	Value string
	Label string
}

var Formalities = func() []Option {
	out := make([]Option, len(formality.Values))
	for i, v := range formality.Values {
		out[i] = Option{Value: v, Label: formality.Label(v)}
	}
	return out
}()

func FormalityLabel(v string) string {
	return formality.Label(v)
}

func FormalityRank(v string) (int, bool) {
	return formality.Rank(v)
}

func ParseFormality(raw string) (string, bool) {
	return formality.Parse(raw)
}

func IsSuit(item Item) bool {
	return item.Category == "Outerwear" && item.OuterwearType == "Suit"
}

func normalizeFormality(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	v, ok := ParseFormality(raw)
	if !ok {
		return "", ErrInvalidFormality
	}
	return v, nil
}

type FormalitySuggester interface {
	SuggestFormality(ctx context.Context, items []ai.FormalityItem) (map[string]string, error)
}

func (s *ItemService) SuggestFormality(ctx context.Context, itemID uuid.UUID) (string, error) {
	item, err := s.GetItem(ctx, itemID)
	if err != nil {
		return "", err
	}
	if s.formality == nil {
		return "", ErrFormalityUnavailable
	}
	in := formalityItem(item)
	got, err := s.formality.SuggestFormality(ctx, []ai.FormalityItem{in})
	if err != nil {
		return "", fmt.Errorf("failed to suggest formality: %w: %w", ErrFormalityUnavailable, err)
	}
	value, ok := ParseFormality(got[in.ID])
	if !ok {
		return "", ErrFormalityUnavailable
	}
	return value, nil
}

func (s *ItemService) SetItemFormality(ctx context.Context, itemID uuid.UUID, value string) (Item, error) {
	value, err := normalizeFormality(value)
	if err != nil {
		return Item{}, err
	}
	row, err := s.queries.SetItemFormality(ctx, db.SetItemFormalityParams{ID: itemID, Formality: optionalStringParam(value)})
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item formality: %w", err)
	}
	return ItemFromRow(row), nil
}

func formalityItem(item Item) ai.FormalityItem {
	return ai.FormalityItem{
		ID:          item.ID.String(),
		Name:        item.Name,
		Category:    item.Category,
		Type:        firstNonEmpty(item.AccessoryType, item.OuterwearType),
		Brand:       item.Brand,
		Materials:   FormatMaterials(item.Materials),
		Description: item.Description,
	}
}
