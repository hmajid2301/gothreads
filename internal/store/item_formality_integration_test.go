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

func TestIntegrationItemStore_Formality(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	otherCtx := authContext(t.Context(), otherID)

	suit, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Navy Check Suit", Category: "Outerwear", OuterwearType: "Suit", Formality: "smart"})
	require.NoError(t, err)
	assert.Equal(t, "smart", suit.Formality)
	assert.True(t, service.IsSuit(suit))
	shirt, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford Shirt", Category: "Tops", Formality: "smart"})
	require.NoError(t, err)
	tee, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Grey Tee", Category: "Tops"})
	require.NoError(t, err)
	_, err = env.items.CreateItem(otherCtx, otherID, service.CreateItemInput{Name: "Other Shirt", Category: "Tops", Formality: "smart"})
	require.NoError(t, err)

	updated, err := env.items.UpdateItem(ctx, tee.ID, service.UpdateItemInput{Name: "Grey Tee", Category: "Tops", Formality: "casual"})
	require.NoError(t, err)
	assert.Equal(t, "casual", updated.Formality)
	read, err := env.items.GetItem(ctx, tee.ID)
	require.NoError(t, err)
	assert.Equal(t, "casual", read.Formality)

	cleared, err := env.items.UpdateItem(ctx, tee.ID, service.UpdateItemInput{Name: "Grey Tee", Category: "Tops"})
	require.NoError(t, err)
	assert.Empty(t, cleared.Formality)

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []uuid.UUID
	}{
		{name: "by value", filter: service.ItemFilter{Formality: "smart"}, want: []uuid.UUID{suit.ID, shirt.ID}},
		{name: "not set", filter: service.ItemFilter{Formality: "none"}, want: []uuid.UUID{tee.ID}},
		{name: "with category", filter: service.ItemFilter{Formality: "smart", Category: "Tops"}, want: []uuid.UUID{shirt.ID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found, err := env.items.SearchItems(ctx, tt.filter)
			require.NoError(t, err)

			assert.ElementsMatch(t, tt.want, itemIDs(found))
		})
	}
}

func TestIntegrationBulkSetItemFormality(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	otherCtx := authContext(t.Context(), otherID)
	a := createItem(t, ctx, env.items, userID)
	b := createItem(t, ctx, env.items, userID)
	theirs := createItem(t, otherCtx, env.items, otherID)
	bulk := store.NewItemBulkStore(db.New(env.pool))

	res, err := bulk.BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a.ID, b.ID, theirs.ID}, Formality: "casual"})
	require.NoError(t, err)
	assert.Equal(t, 2, res.Count)
	got, err := env.items.GetItem(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, "casual", got.Formality)
	untouched, err := env.items.GetItem(otherCtx, theirs.ID)
	require.NoError(t, err)
	assert.Empty(t, untouched.Formality)

	res, err = bulk.BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a.ID}})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Count)
	got, err = env.items.GetItem(ctx, a.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Formality)
}
