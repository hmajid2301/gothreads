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

func TestIntegrationItemStore_Pattern(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	otherCtx := authContext(t.Context(), otherID)

	suit, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Navy Check Suit", Category: "Outerwear", Pattern: "check"})
	require.NoError(t, err)
	assert.Equal(t, "check", suit.Pattern)
	striped, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Breton Striped Tee", Category: "Tops", Color: "navy"})
	require.NoError(t, err)
	assert.Equal(t, "stripes", striped.Pattern)
	tee, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Grey Tee", Category: "Tops"})
	require.NoError(t, err)
	assert.Empty(t, tee.Pattern)
	_, err = env.items.CreateItem(otherCtx, otherID, service.CreateItemInput{Name: "Other Check", Category: "Tops", Pattern: "check"})
	require.NoError(t, err)

	updated, err := env.items.UpdateItem(ctx, tee.ID, service.UpdateItemInput{Name: "Grey Tee", Category: "Tops", Pattern: "knit"})
	require.NoError(t, err)
	assert.Equal(t, "knit", updated.Pattern)
	read, err := env.items.GetItem(ctx, tee.ID)
	require.NoError(t, err)
	assert.Equal(t, "knit", read.Pattern)

	cleared, err := env.items.UpdateItem(ctx, tee.ID, service.UpdateItemInput{Name: "Grey Tee", Category: "Tops"})
	require.NoError(t, err)
	assert.Empty(t, cleared.Pattern)

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []uuid.UUID
	}{
		{name: "by value", filter: service.ItemFilter{Pattern: "check"}, want: []uuid.UUID{suit.ID}},
		{name: "not set", filter: service.ItemFilter{Pattern: "none"}, want: []uuid.UUID{tee.ID}},
		{name: "with category", filter: service.ItemFilter{Pattern: "check", Category: "Outerwear"}, want: []uuid.UUID{suit.ID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found, err := env.items.SearchItems(ctx, tt.filter)
			require.NoError(t, err)

			assert.ElementsMatch(t, tt.want, itemIDs(found))
		})
	}
}

func TestIntegrationBulkSetItemPattern(t *testing.T) {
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

	res, err := bulk.BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a.ID, b.ID, theirs.ID}, Pattern: "check"})
	require.NoError(t, err)
	assert.Equal(t, 2, res.Count)
	got, err := env.items.GetItem(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, "check", got.Pattern)
	untouched, err := env.items.GetItem(otherCtx, theirs.ID)
	require.NoError(t, err)
	assert.Empty(t, untouched.Pattern)

	res, err = bulk.BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a.ID}})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Count)
	got, err = env.items.GetItem(ctx, a.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Pattern)
}
