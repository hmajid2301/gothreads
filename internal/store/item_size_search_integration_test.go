package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationItemSizeSearch(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	create := func(input service.CreateItemInput) service.Item {
		item, err := env.items.CreateItem(ctx, userID, input)
		require.NoError(t, err)
		return item
	}
	ukShoe := create(service.CreateItemInput{Name: "Boots", Category: "Shoes", Size: service.ItemSize{Main: &service.Size{System: service.SizeUK, Value: "9"}}})
	euShoe := create(service.CreateItemInput{Name: "Trainers", Category: "Shoes", Size: service.ItemSize{Main: &service.Size{System: service.SizeUS, Value: "9"}}})
	_, err := env.pool.Exec(ctx, `UPDATE items SET size_system = 'eu' WHERE id = $1`, euShoe.ID)
	require.NoError(t, err)
	tee := create(service.CreateItemInput{Name: "Tee", Category: "Tops", Size: service.ItemSize{Main: &service.Size{System: service.SizeChest, Value: "38"}}})
	coat := create(service.CreateItemInput{Name: "Coat", Category: "Outerwear", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}, Extra: []service.Size{{System: service.SizeEUTailored, Value: "48R"}}}})
	capItem := create(service.CreateItemInput{Name: "Cap", Category: "Accessories", Size: service.ItemSize{Main: &service.Size{System: service.SizeOther, Value: "Adjustable"}}})

	tests := []struct {
		name  string
		query string
		want  []service.Item
	}{
		{name: "system word and number", query: "uk 9", want: []service.Item{ukShoe}},
		{name: "eu 9 excludes uk", query: "eu 9", want: []service.Item{euShoe}},
		{name: "chest system word", query: "chest", want: []service.Item{tee}},
		{name: "extra tailored size", query: "48R", want: []service.Item{coat}},
		{name: "other size as typed", query: "adjustable", want: []service.Item{capItem}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.SearchItems(ctx, service.ItemFilter{Query: tt.query})
			require.NoError(t, err)
			assert.Equal(t, itemIDs(tt.want), itemIDs(got))
		})
	}
}

func TestIntegrationSizeLabelMatchesGo(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)

	tests := []service.Size{
		{System: service.SizeUK, Value: "9"},
		{System: service.SizeEU, Value: "42.5"},
		{System: service.SizeUS, Value: "9"},
		{System: service.SizeCM, Value: "26.5"},
		{System: service.SizeLetter, Value: "M"},
		{System: service.SizeChest, Value: "38"},
		{System: service.SizeUKDress, Value: "12"},
		{System: service.SizeUKTailored, Value: "38R"},
		{System: service.SizeEUTailored, Value: "48R"},
		{System: service.SizeWaistLeg, Value: "32/32"},
		{System: service.SizeOneSize, Value: "One size"},
		{System: service.SizeOther, Value: "Adjustable"},
	}

	for _, tt := range tests {
		t.Run(string(tt.System), func(t *testing.T) {
			var got *string
			err := env.pool.QueryRow(t.Context(), `SELECT size_label($1, $2)`, string(tt.System), tt.Value).Scan(&got)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.String(), *got)
		})
	}

	var nul *string
	require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT size_label(NULL, 'x')`).Scan(&nul))
	assert.Nil(t, nul)
}
