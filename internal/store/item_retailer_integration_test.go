package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationItemStore_Retailer(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	created, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Overshirt", Category: "Tops", Retailer: "Selfridges"})
	require.NoError(t, err)
	assert.Equal(t, "Selfridges", created.Retailer)

	read, err := env.items.GetItem(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Selfridges", read.Retailer)

	listed, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "Selfridges", listed[0].Retailer)

	clone, err := env.items.CloneItem(ctx, userID, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Selfridges", clone.Retailer)

	updated, err := env.items.UpdateItem(ctx, created.ID, service.UpdateItemInput{Name: "Overshirt", Category: "Tops", Retailer: "Uniqlo"})
	require.NoError(t, err)
	assert.Equal(t, "Uniqlo", updated.Retailer)

	cleared, err := env.items.UpdateItem(ctx, created.ID, service.UpdateItemInput{Name: "Overshirt", Category: "Tops"})
	require.NoError(t, err)
	assert.Empty(t, cleared.Retailer)
}

func TestIntegrationItemStore_ListRetailers(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	for _, retailer := range []string{"Selfridges", "selfridges", "arket", "", "Uniqlo"} {
		_, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops", Retailer: retailer})
		require.NoError(t, err)
	}
	_, err := env.items.CreateItem(authContext(t.Context(), otherID), otherID, service.CreateItemInput{Name: "Secret", Category: "Tops", Retailer: "Harrods"})
	require.NoError(t, err)

	got, err := db.New(env.pool).ListRetailers(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"arket", "Selfridges", "Uniqlo"}, got)
}
