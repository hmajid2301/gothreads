package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemPhotoStore_Lifecycle(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	ctx := env.ownerCtx
	queries := db.New(env.pool)
	transactions := store.NewItemTransactions(env.pool)
	_, err := queries.SetItemImage(ctx, db.SetItemImageParams{ID: env.item.ID, ImageUrl: "/images/front.png"})
	require.NoError(t, err)

	back, err := transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/back.png", MaxPhotos: 2})
	require.NoError(t, err)
	detail, err := transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/detail.png", MaxPhotos: 2})
	require.NoError(t, err)

	_, err = transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/third.png", MaxPhotos: 2})
	require.ErrorIs(t, err, service.ErrNotFound, "limit enforced in SQL")

	item, err := env.items.GetItem(ctx, env.item.ID)
	require.NoError(t, err)
	require.Len(t, item.Photos, 2)
	assert.Equal(t, "/images/back.png", item.Photos[0].ImageURL)
	assert.Equal(t, "/images/detail.png", item.Photos[1].ImageURL)

	require.NoError(t, env.items.SetItemPhotoAsCover(ctx, env.item.ID, back.ID))
	item, err = env.items.GetItem(ctx, env.item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/back.png", item.ImageURL)
	assert.Equal(t, "/images/front.png", item.Photos[0].ImageURL, "old cover takes the photo's slot")

	deletion := db.DeleteItemPhotoParams{ItemID: env.item.ID, ID: detail.ID}
	url, err := queries.DeleteItemPhoto(ctx, deletion)
	require.NoError(t, err)
	assert.Equal(t, "/images/detail.png", url)
	_, err = queries.DeleteItemPhoto(ctx, deletion)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}

func TestIntegrationItemPhotoStore_CoverlessSwapRemovesPhotoRow(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	transactions := store.NewItemTransactions(env.pool)
	photo, err := transactions.CreateItemPhoto(env.ownerCtx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/only.png", MaxPhotos: 8})
	require.NoError(t, err)

	require.NoError(t, env.items.SetItemPhotoAsCover(env.ownerCtx, env.item.ID, photo.ID))
	item, err := env.items.GetItem(env.ownerCtx, env.item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/only.png", item.ImageURL)
	assert.Empty(t, item.Photos)
}

func TestIntegrationItemPhotoStore_Isolation(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	queries := db.New(env.pool)
	transactions := store.NewItemTransactions(env.pool)
	photo, err := transactions.CreateItemPhoto(env.ownerCtx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/back.png", MaxPhotos: 8})
	require.NoError(t, err)

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	_, err = transactions.CreateItemPhoto(strangerCtx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/evil.png", MaxPhotos: 8})
	require.ErrorIs(t, err, service.ErrNotFound)
	deletion := db.DeleteItemPhotoParams{ItemID: env.item.ID, ID: photo.ID}
	_, err = queries.DeleteItemPhoto(strangerCtx, deletion)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.ErrorIs(t, env.items.SetItemPhotoAsCover(strangerCtx, env.item.ID, photo.ID), service.ErrItemNotFound)

	env.createLink(t, "live", nil)
	shared, err := env.items.GetItem(shareContext(t.Context(), "live"), env.item.ID)
	require.NoError(t, err)
	require.Len(t, shared.Photos, 1, "share viewers see photos of shared items")
	_, err = queries.DeleteItemPhoto(shareContext(t.Context(), "live"), deletion)
	require.ErrorIs(t, err, pgx.ErrNoRows, "share viewers cannot delete")
}
