package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/visual"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

var embedKey = visual.ModelKey{Model: "embeddinggemma-2:440m", Dims: 2}

func TestIntegrationEmbeddingStore_UpsertAndRLS(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	embeddings := store.NewEmbeddingStore(pool)
	userID, otherID := createUser(t, pool), createUser(t, pool)
	ctx, otherCtx := authContext(t.Context(), userID), authContext(t.Context(), otherID)
	tee := createCoveredItem(t, ctx, pool, "Tee")
	jeans := createCoveredItem(t, ctx, pool, "Jeans")

	require.NoError(t, embeddings.UpsertItemEmbedding(ctx, visual.Embedding{ItemID: tee.ID, Model: embedKey.Model, Dims: 2, ImageKey: tee.ImageURL, Vector: []float32{1, 0}}))
	require.NoError(t, embeddings.UpsertItemEmbedding(ctx, visual.Embedding{ItemID: tee.ID, Model: embedKey.Model, Dims: 2, ImageKey: tee.ImageURL, Vector: []float32{0, 1}}))
	require.NoError(t, embeddings.UpsertItemEmbedding(ctx, visual.Embedding{ItemID: jeans.ID, Model: "old-model", Dims: 2, ImageKey: jeans.ImageURL, Vector: []float32{1, 0}}))

	got, err := embeddings.GetItemEmbedding(ctx, tee.ID)
	require.NoError(t, err)
	require.Equal(t, []float32{0, 1}, got.Vector)
	current, err := embeddings.ListCurrentItemEmbeddings(ctx, embedKey)
	require.NoError(t, err)
	require.Equal(t, map[uuid.UUID][]float32{tee.ID: {0, 1}}, current)
	progress, err := embeddings.CountProgress(ctx, embedKey)
	require.NoError(t, err)
	require.Equal(t, visual.Progress{Indexed: 1, Total: 2}, progress)

	_, err = embeddings.GetItemEmbedding(otherCtx, tee.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
	otherList, err := embeddings.ListCurrentItemEmbeddings(otherCtx, embedKey)
	require.NoError(t, err)
	require.Empty(t, otherList)
	require.NoError(t, embeddings.UpsertItemEmbedding(otherCtx, visual.Embedding{ItemID: tee.ID, Model: embedKey.Model, Dims: 2, ImageKey: tee.ImageURL, Vector: []float32{1, 0}}))
	got, err = embeddings.GetItemEmbedding(ctx, tee.ID)
	require.NoError(t, err)
	require.Equal(t, []float32{0, 1}, got.Vector, "another user's upsert must not overwrite")
	_, err = pool.Exec(otherCtx, `INSERT INTO item_embeddings (item_id, user_id, model, dims, image_key, embedding) VALUES ($1, $2, 'm', 1, 'k', '{1}')`, jeans.ID, userID)
	require.Error(t, err, "RLS must reject writing another user's row")

	_, err = pool.Exec(ctx, `UPDATE item_embeddings SET embedding = '{1,0,0}' WHERE item_id = $1`, tee.ID)
	require.ErrorContains(t, err, "item_embeddings_check")
}

func TestIntegrationEmbeddingStore_SweepFunctions(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	embeddings := store.NewEmbeddingStore(pool)
	userA, userB := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), userA), authContext(t.Context(), userB)

	missing := createCoveredItem(t, ctxA, pool, "Missing")
	current := createCoveredItem(t, ctxA, pool, "Current")
	staleKey := createCoveredItem(t, ctxB, pool, "Stale key")
	staleModel := createCoveredItem(t, ctxB, pool, "Stale model")
	staleDims := createCoveredItem(t, ctxB, pool, "Stale dims")
	pending := createCoveredItem(t, ctxB, pool, "Pending")
	_, err := gothreadstest.NewItemService(pool).CreateItem(ctxA, userA, service.CreateItemInput{Name: "No cover", Category: "Tops"})
	require.NoError(t, err)
	upsert := func(ctx context.Context, item service.Item, e visual.Embedding) {
		t.Helper()
		e.ItemID = item.ID
		require.NoError(t, embeddings.UpsertItemEmbedding(ctx, e))
	}
	upsert(ctxA, current, visual.Embedding{Model: embedKey.Model, Dims: 2, ImageKey: current.ImageURL, Vector: []float32{1, 0}})
	upsert(ctxB, staleKey, visual.Embedding{Model: embedKey.Model, Dims: 2, ImageKey: "/images/old.png", Vector: []float32{1, 0}})
	upsert(ctxB, staleModel, visual.Embedding{Model: "old", Dims: 2, ImageKey: staleModel.ImageURL, Vector: []float32{1, 0}})
	upsert(ctxB, staleDims, visual.Embedding{Model: embedKey.Model, Dims: 3, ImageKey: staleDims.ImageURL, Vector: []float32{1, 0, 0}})
	_, err = pool.Exec(ctxB, `INSERT INTO jobs (user_id, kind, status, resource_type, resource_id) VALUES ($1, 'item.embed', 'queued', 'item', $2)`, userB, pending.ID)
	require.NoError(t, err)

	candidates, err := embeddings.ListItemsNeedingEmbedding(t.Context(), visual.ListNeedingEmbeddingInput{Key: embedKey, Limit: 1000})
	require.NoError(t, err)
	require.ElementsMatch(t, []visual.SweepCandidate{
		{ItemID: missing.ID, UserID: userA},
		{ItemID: staleKey.ID, UserID: userB},
		{ItemID: staleModel.ID, UserID: userB},
		{ItemID: staleDims.ID, UserID: userB},
	}, candidates)
	_, err = embeddings.GetItemEmbedding(ctxA, staleKey.ID)
	require.ErrorIs(t, err, service.ErrNotFound, "the app role still cannot read other users' rows directly")

	_, err = pool.Exec(ctxA, `UPDATE items SET image_url = NULL WHERE id = $1`, current.ID)
	require.NoError(t, err)
	deleted, err := embeddings.DeleteOrphanItemEmbeddings(t.Context())
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted)

	_, err = pool.Exec(ctxB, `INSERT INTO jobs (user_id, kind, status, updated_at) VALUES
		($1, 'item.embed', 'completed', now() - interval '2 days'),
		($1, 'item.embed', 'completed', now()),
		($1, 'item.embed', 'failed', now() - interval '2 days'),
		($1, 'item.embed', 'failed', now() - interval '8 days'),
		($1, 'item.analyze_upload', 'completed', now() - interval '2 days')`, userB)
	require.NoError(t, err)
	pruned, err := embeddings.PruneItemEmbedJobs(t.Context())
	require.NoError(t, err)
	require.Equal(t, int64(2), pruned)
	var left int
	require.NoError(t, pool.QueryRow(ctxB, `SELECT count(*) FROM jobs`).Scan(&left))
	require.Equal(t, 4, left)
}

func TestIntegrationEmbeddingStore_ListingCap(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	_, err := pool.Exec(ctx, `INSERT INTO items (user_id, name, category, image_url)
		SELECT $1, 'Tee ' || n, 'Tops', '/images/items/' || n || '.png' FROM generate_series(1, 201) n`, userID)
	require.NoError(t, err)

	candidates, err := store.NewEmbeddingStore(pool).ListItemsNeedingEmbedding(t.Context(), visual.ListNeedingEmbeddingInput{Key: embedKey, Limit: 1000})

	require.NoError(t, err)
	require.Len(t, candidates, 200)
}

func TestIntegrationItemTransactions_MarkAsCopyMatchesClone(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	queries := db.New(pool)
	items := service.NewItemService(service.NewItemServiceInput{Queries: queries, Transactions: store.NewItemTransactions(pool)})
	original := createCoveredItem(t, ctx, pool, "Navy Crew Tee")
	draft, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "AI named tee", Category: "Tops", IsDraft: true, ImageURL: "/images/items/draft.png"})
	require.NoError(t, err)
	second, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Another", Category: "Tops", IsDraft: true})
	require.NoError(t, err)

	_, err = items.MarkAsCopy(ctx, service.MarkAsCopyInput{ItemID: draft.ID, OfItemID: original.ID})
	require.NoError(t, err)
	_, err = items.MarkAsCopy(ctx, service.MarkAsCopyInput{ItemID: second.ID, OfItemID: draft.ID})
	require.NoError(t, err)

	copies, err := items.ListCopies(ctx, &original.ID)
	require.NoError(t, err)
	require.Len(t, copies, 3)
	require.Equal(t, original.ID, copies[0].ID)
	for _, c := range copies {
		require.NotNil(t, c.GroupID)
		require.Equal(t, original.ID, *c.GroupID, "the first copy's ID becomes the group, as CloneItem does")
	}
	got, err := items.GetItem(ctx, draft.ID)
	require.NoError(t, err)
	require.Equal(t, "AI named tee", got.Name)
	require.True(t, got.IsDraft)
	require.Equal(t, "/images/items/draft.png", got.ImageURL)

	other, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Other", Category: "Tops"})
	require.NoError(t, err)
	merged, err := items.MarkAsCopy(ctx, service.MarkAsCopyInput{ItemID: draft.ID, OfItemID: other.ID})
	require.NoError(t, err)
	require.Equal(t, 4, merged.CopyCount, "the draft brings its whole group along")
	strangerCtx := authContext(t.Context(), createUser(t, pool))
	_, err = items.MarkAsCopy(strangerCtx, service.MarkAsCopyInput{ItemID: draft.ID, OfItemID: other.ID})
	require.ErrorIs(t, err, service.ErrItemNotFound)
}

func createCoveredItem(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) service.Item {
	t.Helper()
	item, err := gothreadstest.NewItemService(pool).CreateItem(ctx, identity.GetFromContext(ctx).UserID, service.CreateItemInput{
		Name: name, Category: "Tops", ImageURL: fmt.Sprintf("/images/items/%s.png", uuid.Must(uuid.NewV7())),
	})
	require.NoError(t, err)
	return item
}
