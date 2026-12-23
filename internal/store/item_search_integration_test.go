package store_test

import (
	"fmt"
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
	tee := create(service.CreateItemInput{Name: "Air Max running tee", Category: "Tops", Brand: "Nike", Color: "Black", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}, Extra: []service.Size{{System: service.SizeChest, Value: "38"}}}, Materials: []service.Material{{Name: "Polyester"}}})
	jeans := create(service.CreateItemInput{Name: "501 Jeans", Category: "Bottoms", Brand: "Levi's", Color: "Blue", Size: service.ItemSize{Main: &service.Size{System: service.SizeOther, Value: "32"}}, Materials: []service.Material{{Name: "Cotton", Percent: intPtr(98)}, {Name: "Elastane", Percent: intPtr(2)}}})
	shirt := create(service.CreateItemInput{Name: "Oxford", Category: "Tops", Brand: "Uniqlo", Color: "blue", Description: "Crisp cotton shirts for work", Materials: []service.Material{{Name: "cotton"}}})
	nikeNote := create(service.CreateItemInput{Name: "Plain hoodie", Category: "Tops", Description: "Gift from the nike store"})
	overshirt := create(service.CreateItemInput{Name: "The Wool Overshirt", Category: "Outerwear", Brand: "Deeps", Color: "Navy", Materials: []service.Material{{Name: "Wool"}}})
	belt := create(service.CreateItemInput{Name: "Leather belt", Category: "Accessories", AccessoryType: "Belt", Color: "Brown"})
	archived := create(service.CreateItemInput{Name: "Old Nike jacket", Category: "Outerwear", Brand: "Nike"})
	_, err := env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: archived.ID, Archived: true})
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
		{name: "no filter lists all active newest first", filter: service.ItemFilter{}, want: []service.Item{belt, overshirt, nikeNote, shirt, jeans, tee}},
		{name: "prefix matches partial word", filter: service.ItemFilter{Query: "nik"}, want: []service.Item{tee, nikeNote}},
		{name: "stemming matches plural, substring finds compounds", filter: service.ItemFilter{Query: "shirt"}, want: []service.Item{shirt, overshirt}},
		{name: "terms are and-ed", filter: service.ItemFilter{Query: "nike tee"}, want: []service.Item{tee}},
		{name: "apostrophes are tolerated", filter: service.ItemFilter{Query: "levi's"}, want: []service.Item{jeans}},
		{name: "stopword-only query matches everything", filter: service.ItemFilter{Query: "the"}, want: []service.Item{belt, overshirt, nikeNote, shirt, jeans, tee}},
		{name: "colour is searchable", filter: service.ItemFilter{Query: "navy"}, want: []service.Item{overshirt}},
		{name: "material is searchable", filter: service.ItemFilter{Query: "wool"}, want: []service.Item{overshirt}},
		{name: "category is searchable", filter: service.ItemFilter{Query: "outerwear"}, want: []service.Item{overshirt}},
		{name: "accessory type is searchable", filter: service.ItemFilter{Query: "belts"}, want: []service.Item{belt}},
		{name: "typo tolerated", filter: service.ItemFilter{Query: "overshrit"}, want: []service.Item{overshirt}},
		{name: "colour plus category across fields", filter: service.ItemFilter{Query: "blue jeans"}, want: []service.Item{jeans}},
		{name: "name match ranks above description match", filter: service.ItemFilter{Query: "nike"}, want: []service.Item{tee, nikeNote}},
		{name: "mid-word fragment matches", filter: service.ItemFilter{Query: "max"}, want: []service.Item{tee}},
		{name: "no match", filter: service.ItemFilter{Query: "sandals"}, want: []service.Item{}},
		{name: "category exact", filter: service.ItemFilter{Category: "Bottoms"}, want: []service.Item{jeans}},
		{name: "colour is case-insensitive", filter: service.ItemFilter{Color: "BLUE"}, want: []service.Item{shirt, jeans}},
		{name: "swatch matches the keyword-filled swatch", filter: service.ItemFilter{Swatch: "Blue"}, want: []service.Item{shirt, jeans}},
		{name: "unknown swatch is ignored", filter: service.ItemFilter{Swatch: "Teal", Category: "Bottoms"}, want: []service.Item{jeans}},
		{name: "material matches any listed material case-insensitively", filter: service.ItemFilter{Material: "COTTON"}, want: []service.Item{shirt, jeans}},
		{name: "material matches a minor material", filter: service.ItemFilter{Material: "elastane"}, want: []service.Item{jeans}},
		{name: "brand and size combine", filter: service.ItemFilter{Brand: "Nike", Size: &service.Size{System: service.SizeLetter, Value: "M"}}, want: []service.Item{tee}},
		{name: "size excludes other brands", filter: service.ItemFilter{Brand: "Levi's", Size: &service.Size{System: service.SizeLetter, Value: "M"}}, want: []service.Item{}},
		{name: "matches extra size", filter: service.ItemFilter{Size: &service.Size{System: service.SizeChest, Value: "38"}}, want: []service.Item{tee}},
		{name: "material and category combine", filter: service.ItemFilter{Material: "cotton", Category: "Tops"}, want: []service.Item{shirt}},
		{name: "query and category combine", filter: service.ItemFilter{Query: "blue", Category: "Tops"}, want: []service.Item{shirt}},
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
		{Name: "a", Category: "Tops", Brand: "Nike", Color: "Blue", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}}, Materials: []service.Material{{Name: "Wool", Percent: intPtr(80)}, {Name: "Nylon", Percent: intPtr(20)}}},
		{Name: "b", Category: "Tops", Brand: "nike", Color: "black", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "L"}}, Materials: []service.Material{{Name: "wool"}}},
		{Name: "c", Category: "Tops", Brand: "Adidas", Color: " Blue "},
		{Name: "d", Category: "Tops"},
		{Name: "f", Category: "Tops", Color: "Midnight", ColorSwatch: "Navy"},
	}
	for _, input := range inputs {
		_, err := env.items.CreateItem(ctx, userID, input)
		require.NoError(t, err)
	}
	archived, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "e", Category: "Tops", Brand: "Zara", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "XS"}}, Materials: []service.Material{{Name: "Silk"}}})
	require.NoError(t, err)
	_, err = env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: archived.ID, Archived: true})
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	_, err = env.items.CreateItem(authContext(t.Context(), strangerID), strangerID, service.CreateItemInput{Name: "x", Category: "Tops", Brand: "Gucci", Materials: []service.Material{{Name: "Linen"}}})
	require.NoError(t, err)

	got, err := env.items.ListItemFilterValues(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.ItemFilterValues{
		Brands:    []string{"Adidas", "Nike"},
		Swatches:  []string{"Black", "Blue", "Navy"},
		Sizes:     []service.Size{{System: service.SizeLetter, Value: "M"}, {System: service.SizeLetter, Value: "L"}},
		Materials: []string{"Nylon", "Wool"},
	}, got)
}

func TestIntegrationTailoredSizeFilter(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	size := service.ItemSize{
		Main:  &service.Size{System: service.SizeUKTailored, Value: "38R"},
		Extra: []service.Size{{System: service.SizeEUTailored, Value: "48R"}},
	}
	for _, name := range []string{"Blazer", "Overcoat"} {
		_, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: name, Category: "Outerwear", Size: size})
		require.NoError(t, err)
	}

	found, err := env.items.SearchItems(ctx, service.ItemFilter{Size: &service.Size{System: service.SizeEUTailored, Value: "48R"}})
	require.NoError(t, err)
	assert.Len(t, found, 2)

	values, err := env.items.ListItemFilterValues(ctx)
	require.NoError(t, err)
	assert.Equal(t, []service.Size{{System: service.SizeUKTailored, Value: "38R"}, {System: service.SizeEUTailored, Value: "48R"}}, values.Sizes)
}

func TestIntegrationListItemFilterValuesKeepsOtherSizeCase(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	for i, value := range []string{"xl", "XL"} {
		_, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     fmt.Sprintf("Scarf %d", i),
			Category: "Accessories",
			Size:     service.ItemSize{Main: &service.Size{System: service.SizeOther, Value: value}},
		})
		require.NoError(t, err)
	}

	values, err := env.items.ListItemFilterValues(ctx)
	require.NoError(t, err)
	assert.Equal(t, []service.Size{{System: service.SizeOther, Value: "XL"}, {System: service.SizeOther, Value: "xl"}}, values.Sizes)
}
