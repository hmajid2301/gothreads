package store

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *ItemStore) SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error) {
	rows, err := s.queries.SearchItems(ctx, db.SearchItemsParams{
		Terms:    searchTerms(filter.Query),
		Archived: filter.Archived,
		Category: firstNonEmptyPtr(filter.Category),
		Brand:    firstNonEmptyPtr(filter.Brand),
		Color:    firstNonEmptyPtr(filter.Color),
		Size:     firstNonEmptyPtr(filter.Size),
		Material: firstNonEmptyPtr(filter.Material),
		Favourite: filter.Favourite,
		Season:    firstNonEmptyPtr(filter.Season),
		DraftsOnly: filter.DraftsOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to search items: %w", err)
	}
	items := make([]service.Item, len(rows))
	for i, row := range rows {
		items[i] = toItemWithThreshold(row.Item, row.LaundryThreshold)
	}
	return items, nil
}

func (s *ItemStore) ListItemFilterValues(ctx context.Context) (service.ItemFilterValues, error) {
	rows, err := s.queries.ListItemFilterValues(ctx)
	if err != nil {
		return service.ItemFilterValues{}, fmt.Errorf("failed to list item filter values: %w", err)
	}
	var values service.ItemFilterValues
	for _, row := range rows {
		switch row.Facet {
		case "brand":
			values.Brands = append(values.Brands, row.Value)
		case "color":
			values.Colors = append(values.Colors, row.Value)
		case "size":
			values.Sizes = append(values.Sizes, row.Value)
		case "material":
			values.Materials = append(values.Materials, row.Value)
		}
	}
	return values, nil
}

func searchTerms(query string) []string {
	terms := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if terms == nil {
		return []string{}
	}
	return terms
}
