package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationItemPhotoStore_Lifecycle(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	ctx := env.ownerCtx
	_, err := env.items.SetItemImage(ctx, env.item.ID, "/images/front.png")
	require.NoError(t, err)

	back, err := env.items.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/back.png", MaxPhotos: 2})
	require.NoError(t, err)
	detail, err := env.items.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/detail.png", MaxPhotos: 2})
	require.NoError(t, err)

	_, err = env.items.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/third.png", MaxPhotos: 2})
	require.ErrorIs(t, err, service.ErrNotFound, "limit enforced in SQL")

	item, err := env.items.GetItem(ctx, env.item.ID)
	require.NoError(t, err)
	require.Len(t, item.Photos, 2)
	assert.Equal(t, "/images/back.png", item.Photos[0].ImageURL)
	assert.Equal(t, "/images/detail.png", item.Photos[1].ImageURL)

	require.NoError(t, env.items.SwapItemPhotoWithCover(ctx, env.item.ID, back.ID))
	item, err = env.items.GetItem(ctx, env.item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/back.png", item.ImageURL)
	assert.Equal(t, "/images/front.png", item.Photos[0].ImageURL, "old cover takes the photo's slot")

	url, err := env.items.DeleteItemPhoto(ctx, env.item.ID, detail.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/detail.png", url)
	_, err = env.items.DeleteItemPhoto(ctx, env.item.ID, detail.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationItemPhotoStore_CoverlessSwapRemovesPhotoRow(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	photo, err := env.items.CreateItemPhoto(env.ownerCtx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/only.png", MaxPhotos: 8})
	require.NoError(t, err)

	require.NoError(t, env.items.SwapItemPhotoWithCover(env.ownerCtx, env.item.ID, photo.ID))
	item, err := env.items.GetItem(env.ownerCtx, env.item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/only.png", item.ImageURL)
	assert.Empty(t, item.Photos)
}

func TestIntegrationItemPhotoStore_Isolation(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	photo, err := env.items.CreateItemPhoto(env.ownerCtx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/back.png", MaxPhotos: 8})
	require.NoError(t, err)

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	_, err = env.items.CreateItemPhoto(strangerCtx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/evil.png", MaxPhotos: 8})
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = env.items.DeleteItemPhoto(strangerCtx, env.item.ID, photo.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.ErrorIs(t, env.items.SwapItemPhotoWithCover(strangerCtx, env.item.ID, photo.ID), service.ErrNotFound)

	env.createLink(t, "live", nil)
	shared, err := env.items.GetItem(shareContext(t.Context(), "live"), env.item.ID)
	require.NoError(t, err)
	require.Len(t, shared.Photos, 1, "share viewers see photos of shared items")
	_, err = env.items.DeleteItemPhoto(shareContext(t.Context(), "live"), env.item.ID, photo.ID)
	require.ErrorIs(t, err, service.ErrNotFound, "share viewers cannot delete")
}
