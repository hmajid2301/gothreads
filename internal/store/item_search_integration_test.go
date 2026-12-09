package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationItemStore_SearchItems(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	create := func(input service.CreateItemInput) service.Item {
		item, err := env.items.CreateItem(ctx, userID, input)
		require.NoError(t, err)
		return item
	}
	tee := create(service.CreateItemInput{Name: "Air Max running tee", Category: "Tops", Brand: "Nike", Color: "Black", Size: "M"})
	jeans := create(service.CreateItemInput{Name: "501 Jeans", Category: "Bottoms", Brand: "Levi's", Color: "Blue", Size: "32"})
	shirt := create(service.CreateItemInput{Name: "Oxford", Category: "Tops", Brand: "Uniqlo", Color: "blue", Description: "Crisp cotton shirts for work"})
	nikeNote := create(service.CreateItemInput{Name: "Plain hoodie", Category: "Tops", Description: "Gift from the nike store"})
	archived := create(service.CreateItemInput{Name: "Old Nike jacket", Category: "Outerwear", Brand: "Nike"})
	_, err := env.items.SetItemArchived(ctx, archived.ID, true)
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	_, err = env.items.CreateItem(strangerCtx, strangerID, service.CreateItemInput{Name: "Nike socks", Category: "Accessories", Brand: "Nike"})
	require.NoError(t, err)

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []service.Item
	}{
		{name: "no filter lists all active newest first", filter: service.ItemFilter{}, want: []service.Item{nikeNote, shirt, jeans, tee}},
		{name: "prefix matches partial word", filter: service.ItemFilter{Query: "nik"}, want: []service.Item{tee, nikeNote}},
		{name: "stemming matches plural", filter: service.ItemFilter{Query: "shirt"}, want: []service.Item{shirt}},
		{name: "terms are and-ed", filter: service.ItemFilter{Query: "nike tee"}, want: []service.Item{tee}},
		{name: "apostrophes are tolerated", filter: service.ItemFilter{Query: "levi's"}, want: []service.Item{jeans}},
		{name: "stopword-only query matches everything", filter: service.ItemFilter{Query: "the"}, want: []service.Item{nikeNote, shirt, jeans, tee}},
		{name: "no match", filter: service.ItemFilter{Query: "sandals"}, want: []service.Item{}},
		{name: "category exact", filter: service.ItemFilter{Category: "Bottoms"}, want: []service.Item{jeans}},
		{name: "colour is case-insensitive", filter: service.ItemFilter{Color: "BLUE"}, want: []service.Item{shirt, jeans}},
		{name: "brand and size combine", filter: service.ItemFilter{Brand: "nike", Size: "m"}, want: []service.Item{tee}},
		{name: "query and category combine", filter: service.ItemFilter{Query: "blue", Category: "Tops"}, want: []service.Item{}},
		{name: "archived scope", filter: service.ItemFilter{Query: "nike", Archived: true}, want: []service.Item{archived}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.SearchItems(ctx, tt.filter)
			require.NoError(t, err)
			assert.Equal(t, itemIDs(tt.want), itemIDs(got))
		})
	}
}

func TestIntegrationItemStore_ListItemFilterValues(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	inputs := []service.CreateItemInput{
		{Name: "a", Category: "Tops", Brand: "Nike", Color: "Blue", Size: "M"},
		{Name: "b", Category: "Tops", Brand: "nike", Color: "black", Size: "L"},
		{Name: "c", Category: "Tops", Brand: "Adidas", Color: " Blue "},
		{Name: "d", Category: "Tops"},
	}
	for _, input := range inputs {
		_, err := env.items.CreateItem(ctx, userID, input)
		require.NoError(t, err)
	}
	archived, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "e", Category: "Tops", Brand: "Zara", Size: "XS"})
	require.NoError(t, err)
	_, err = env.items.SetItemArchived(ctx, archived.ID, true)
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	_, err = env.items.CreateItem(authContext(t.Context(), strangerID), strangerID, service.CreateItemInput{Name: "x", Category: "Tops", Brand: "Gucci"})
	require.NoError(t, err)

	got, err := env.items.ListItemFilterValues(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.ItemFilterValues{
		Brands: []string{"Adidas", "Nike"},
		Colors: []string{"black", "Blue"},
		Sizes:  []string{"L", "M"},
	}, got)
}
