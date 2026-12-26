package pages

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitRailFillMatchesChipFill(t *testing.T) {
	t.Parallel()

	tests := []components.FilterKind{
		components.FilterKindIs,
		components.FilterKindCategory,
		components.FilterKindBrand,
		components.FilterKindAttribute,
		components.FilterKindCollection,
	}
	for _, kind := range tests {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()

			var want []string
			for _, class := range strings.Fields(components.FilterChipFill(kind)) {
				want = append(want, fmt.Sprintf("has-checked:%s", class))
			}

			assert.Equal(t, strings.Join(want, " "), railFill(kind))
		})
	}
}

func TestUnitRailGroupKindMatchesChipKind(t *testing.T) {
	t.Parallel()

	col := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	size := service.Size{System: service.SizeLetter, Value: "M"}
	view := WardrobeView{
		ShowArchived: true,
		Collections:  []service.Collection{col},
		FilterValues: service.ItemFilterValues{Brands: []string{"Uniqlo"}, Materials: []string{"Wool"}, Sizes: []service.Size{size}},
		Filter: service.ItemFilter{
			Archived: true, Brand: "Uniqlo", Material: "Wool", Size: &size, Season: "winter", Formality: "smart",
			Pattern: "check", Fit: service.FitFilterPoor, Collection: &col.ID, Destination: "donated",
		},
	}
	chips := map[string]components.FilterKind{}
	for _, f := range view.activeFilters() {
		chips[f.Key] = f.Kind
	}

	groups := view.moreGroups()
	require.NotEmpty(t, groups)
	for _, g := range groups {
		t.Run(g.Name, func(t *testing.T) {
			t.Parallel()

			kind, ok := chips[g.Name]
			require.True(t, ok)
			assert.Equal(t, kind, g.Fill)
		})
	}
}
