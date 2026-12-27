package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemStore_AbandonedReplacement(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	tx := store.NewItemTransactions(env.pool)
	q := db.New(env.pool)
	input := service.CreateItemPhotoParams{ItemID: item.ID, UploadKey: "abandoned.png", MaxPhotos: service.MaxItemPhotos}
	require.NoError(t, tx.RecordReplacementImage(ctx, input.UploadKey))

	_, err := q.SettleOrphanUploadCandidate(ctx, input.UploadKey)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	_, err = env.pool.Exec(ctx, `UPDATE upload_objects SET updated_at = now() - interval '2 hours' WHERE key = $1`, input.UploadKey)
	require.NoError(t, err)
	work, err := store.NewUploadObjectStore(env.pool).ListUploadObjectWork(ctx, 10)
	require.NoError(t, err)
	require.Len(t, work, 1)
	require.Equal(t, input.UploadKey, work[0].Key)
	require.Equal(t, "orphan", work[0].Work)
	state, err := q.SettleOrphanUploadCandidate(ctx, input.UploadKey)
	require.NoError(t, err)
	require.Equal(t, "claimed_for_delete", state)

	_, err = tx.CreateItemPhoto(ctx, input)
	require.Error(t, err)
	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	require.Empty(t, got.Photos)
}

func TestIntegrationItemStore_ReplacementMigrationRoundTrip(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ctx := authContext(t.Context(), createUser(t, env.pool))
	tx := store.NewItemTransactions(env.pool)
	q := db.New(env.pool)
	require.NoError(t, tx.RecordReplacementImage(ctx, "replacement.png"))

	gothreadstest.MigrateDownTo(t, env.pool, 20261220000002)

	var role string
	err := env.pool.QueryRow(ctx, `SELECT role FROM upload_objects WHERE key = 'replacement.png'`).Scan(&role)
	require.NoError(t, err)
	require.Equal(t, "candidate", role)

	gothreadstest.MigrateUpTo(t, env.pool, 20261220000003)

	require.NoError(t, tx.RecordReplacementImage(ctx, "another.png"))
	state, err := q.GetUploadObjectState(ctx, "another.png")
	require.NoError(t, err)
	require.Equal(t, "owned", state)
}

func TestIntegrationItemStore_SetItemImage(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	queries := db.New(env.pool)
	firstURL := "/images/a.png"

	tests := []struct {
		name    string
		itemID  uuid.UUID
		url     string
		wantOld *string
		wantErr error
	}{
		{name: "first image returns no old url", itemID: item.ID, url: firstURL},
		{name: "replacing returns the previous url", itemID: item.ID, url: "/images/b.png", wantOld: &firstURL},
		{name: "missing item", itemID: uuid.Must(uuid.NewV7()), url: "/images/c.png", wantErr: pgx.ErrNoRows},
	}

	for _, tt := range tests {
		old, err := queries.SetItemImage(ownerCtx, db.SetItemImageParams{ID: tt.itemID, ImageUrl: tt.url})
		if tt.wantErr != nil {
			require.ErrorIs(t, err, tt.wantErr, tt.name)
			continue
		}
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.wantOld, old, tt.name)
	}

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	_, err := queries.SetItemImage(strangerCtx, db.SetItemImageParams{ID: item.ID, ImageUrl: "/images/evil.png"})
	require.ErrorIs(t, err, pgx.ErrNoRows, "another user's item is hidden by RLS")

	got, err := env.items.GetItem(ownerCtx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/b.png", got.ImageURL)
}
