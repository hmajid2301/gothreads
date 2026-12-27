package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemPhotoStore_Ownership(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		cover     bool
		legacy    bool
		wantState string
	}{
		{name: "last reference is retired", wantState: "claimed_for_delete"},
		{name: "cover still references image", cover: true, wantState: "adopted"},
		{name: "legacy key remains untracked", legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupShareRLS(t)
			ctx := env.ownerCtx
			q := db.New(env.pool)
			tx := store.NewItemTransactions(env.pool)
			params := service.CreateItemPhotoParams{ItemID: env.item.ID, MaxPhotos: 2}
			const key, url = "gallery.png", "/images/gallery.png"
			if tc.legacy {
				params.ImageURL = url
			} else {
				require.NoError(t, tx.RecordReplacementImage(ctx, key))
				params.UploadKey = key
			}
			photo, err := tx.CreateItemPhoto(ctx, params)
			require.NoError(t, err)
			require.Equal(t, url, photo.ImageURL)
			if tc.cover {
				_, err := q.SetItemImage(ctx, db.SetItemImageParams{ID: env.item.ID, ImageUrl: url})
				require.NoError(t, err)
			}

			require.NoError(t, tx.DeleteItemPhoto(ctx, service.DeleteItemPhotoInput{ItemID: env.item.ID, PhotoID: photo.ID}))

			item, err := env.items.GetItem(ctx, env.item.ID)
			require.NoError(t, err)
			require.Empty(t, item.Photos)
			state, err := q.GetUploadObjectState(ctx, key)
			if tc.legacy {
				require.ErrorIs(t, err, pgx.ErrNoRows)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.wantState, state)
			}
		})
	}
}

func TestIntegrationItemPhotoStore_AdoptionRollsBackAtLimit(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	ctx := env.ownerCtx
	tx := store.NewItemTransactions(env.pool)
	_, err := tx.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, ImageURL: "/images/existing.png", MaxPhotos: 1})
	require.NoError(t, err)
	require.NoError(t, tx.RecordReplacementImage(ctx, "excess.png"))

	_, err = tx.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: env.item.ID, UploadKey: "excess.png", MaxPhotos: 1})
	require.ErrorIs(t, err, service.ErrNotFound)

	state, err := db.New(env.pool).GetUploadObjectState(ctx, "excess.png")
	require.NoError(t, err)
	require.Equal(t, "owned", state)
}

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

func TestIntegrationItemPhotoStore_CompleteJobNotFound(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		deleteItem  bool
		missingJob  bool
		wantErr     error
		wantNotItem bool
	}{
		{name: "a deleted item is reported as a missing item", deleteItem: true, wantErr: service.ErrItemNotFound},
		{name: "a missing job is not reported as a missing item", missingJob: true, wantErr: service.ErrNotFound, wantNotItem: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupShareRLS(t)
			ctx := env.ownerCtx
			transactions := store.NewItemTransactions(env.pool)
			job, err := store.NewItemUploadStore(db.New(env.pool)).CreateJob(ctx, service.CreateJobInput{
				UserID: env.ownerID, Kind: service.ItemPhotoJobKind, Label: "back.png", Status: service.JobStatusProcessing, Payload: []byte(`{}`),
			})
			require.NoError(t, err)
			jobID := job.ID
			if tc.missingJob {
				jobID = uuid.Must(uuid.NewV7())
			}
			if tc.deleteItem {
				require.NoError(t, db.New(env.pool).DeleteItem(ctx, env.item.ID))
			}

			_, err = transactions.CompleteItemPhotoJob(ctx, service.CompleteItemPhotoJobInput{
				JobID: jobID, UserID: env.ownerID, ItemID: env.item.ID, UploadKey: "items/back.png", MaxPhotos: service.MaxItemPhotos,
			})

			require.ErrorIs(t, err, tc.wantErr)
			if tc.wantNotItem {
				require.NotErrorIs(t, err, service.ErrItemNotFound)
			}
		})
	}
}
