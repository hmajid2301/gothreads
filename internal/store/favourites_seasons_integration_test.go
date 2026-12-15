package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemStore_FavouritesAndSeasons(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	coat, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Wool coat", Category: "Outerwear", Seasons: []string{"autumn", "winter"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"autumn", "winter"}, coat.Seasons)
	assert.False(t, coat.Favourite)
	tee, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Linen tee", Category: "Tops", Seasons: []string{"summer"}})
	require.NoError(t, err)
	plain, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Plain tee", Category: "Tops"})
	require.NoError(t, err)
	assert.Equal(t, []string{}, plain.Seasons, "untagged is an empty list")

	starred, err := env.items.SetItemFavourite(ctx, tee.ID, true)
	require.NoError(t, err)
	assert.True(t, starred.Favourite)
	_, err = env.items.SetItemFavourite(ctx, coat.ID, true)
	require.NoError(t, err)

	updated, err := env.items.UpdateItem(ctx, coat.ID, service.UpdateItemInput{Name: "Wool coat", Category: "Outerwear", Seasons: []string{"winter"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"winter"}, updated.Seasons)
	assert.True(t, updated.Favourite, "editing details keeps the star")

	_, err = env.pool.Exec(t.Context(), "UPDATE items SET seasons = '{monsoon}' WHERE id = $1", plain.ID)
	require.Error(t, err, "unknown seasons violate the CHECK constraint")

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []uuid.UUID
	}{
		{name: "favourites", filter: service.ItemFilter{Favourite: true}, want: []uuid.UUID{coat.ID, tee.ID}},
		{name: "season", filter: service.ItemFilter{Season: "summer"}, want: []uuid.UUID{tee.ID}},
		{name: "favourites combine with season", filter: service.ItemFilter{Favourite: true, Season: "winter"}, want: []uuid.UUID{coat.ID}},
		{name: "favourites combine with category", filter: service.ItemFilter{Favourite: true, Category: "Tops"}, want: []uuid.UUID{tee.ID}},
		{name: "untagged items never match a season", filter: service.ItemFilter{Season: "spring"}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.SearchItems(ctx, tt.filter)
			require.NoError(t, err)
			ids := make([]uuid.UUID, 0, len(got))
			for _, item := range got {
				ids = append(ids, item.ID)
			}
			assert.ElementsMatch(t, tt.want, ids)
		})
	}

	stranger := authContext(t.Context(), createUser(t, env.pool))
	_, err = env.items.SetItemFavourite(stranger, coat.ID, false)
	require.ErrorIs(t, err, service.ErrItemNotFound, "another user cannot unstar")
	fetched, err := env.items.GetItem(ctx, coat.ID)
	require.NoError(t, err)
	assert.True(t, fetched.Favourite)
}

func TestIntegrationOutfitStore_FavouritesAndSeasons(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)

	beach, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Beach", Tags: []string{"holiday"}, Seasons: []string{"summer"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"summer"}, beach.Seasons)
	ski, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Ski", Tags: []string{"holiday"}, Seasons: []string{"winter"}})
	require.NoError(t, err)
	office, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Office"})
	require.NoError(t, err)

	starred, err := outfits.SetOutfitFavourite(ctx, beach.ID, true)
	require.NoError(t, err)
	assert.True(t, starred.Favourite)
	_, err = outfits.SetOutfitFavourite(ctx, office.ID, true)
	require.NoError(t, err)

	updated, err := outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: ski.ID, Name: "Ski", Tags: []string{"holiday"}, Seasons: []string{"autumn", "winter"}, ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Equal(t, []string{"autumn", "winter"}, updated.Seasons)

	tests := []struct {
		name   string
		filter service.OutfitFilter
		want   []uuid.UUID
	}{
		{name: "no filter lists all", want: []uuid.UUID{beach.ID, ski.ID, office.ID}},
		{name: "favourites", filter: service.OutfitFilter{Favourite: true}, want: []uuid.UUID{beach.ID, office.ID}},
		{name: "season", filter: service.OutfitFilter{Season: "autumn"}, want: []uuid.UUID{ski.ID}},
		{name: "tag combines with favourites", filter: service.OutfitFilter{Tag: "holiday", Favourite: true}, want: []uuid.UUID{beach.ID}},
		{name: "tag combines with season", filter: service.OutfitFilter{Tag: "holiday", Season: "winter"}, want: []uuid.UUID{ski.ID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := outfits.ListOutfits(ctx, tt.filter)
			require.NoError(t, err)
			assert.ElementsMatch(t, tt.want, outfitIDs(got))
		})
	}

	got, err := outfits.GetOutfit(ctx, beach.ID)
	require.NoError(t, err)
	assert.True(t, got.Favourite)
	assert.Equal(t, []string{"summer"}, got.Seasons)

	stranger := authContext(t.Context(), createUser(t, env.pool))
	_, err = outfits.SetOutfitFavourite(stranger, beach.ID, false)
	require.ErrorIs(t, err, service.ErrNotFound, "another user cannot unstar")
}
