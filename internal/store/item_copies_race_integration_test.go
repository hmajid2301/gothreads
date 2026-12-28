package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationItemCopies_AddWaitsOutAMerge(t *testing.T) {
	t.Parallel()

	env := newCopyRaceEnv(t)
	source := env.create(t, "Navy socks", 2)
	target := env.create(t, "Navy socks", 3)
	lock := env.holdGroupLocks(t, *source.GroupID)

	added := make(chan error, 1)
	go func() {
		_, err := env.items.AddItemCopies(env.ctx, service.AddItemCopiesInput{UserID: env.userID, ItemID: source.ID, Count: 1})
		added <- err
	}()
	env.waitForLockWaiters(t, 1)
	_, err := lock.Exec(t.Context(), `UPDATE items SET group_id = $1 WHERE group_id = $2`, *target.GroupID, *source.GroupID)
	require.NoError(t, err)
	require.NoError(t, lock.Commit(t.Context()))

	require.NoError(t, <-added)
	old, err := env.items.ListCopies(env.ctx, source.GroupID)
	require.NoError(t, err)
	assert.Empty(t, old, "nothing is left behind in the merged-away group")
	merged, err := env.items.ListCopies(env.ctx, target.GroupID)
	require.NoError(t, err)
	assert.Len(t, merged, 6)
}

func TestIntegrationItemCopies_AddAndGroupDoNotDeadlock(t *testing.T) {
	t.Parallel()

	env := newCopyRaceEnv(t)
	single := env.create(t, "White oxford", 1)
	other := env.create(t, "White oxford", 1)
	lock := env.holdGroupLocks(t, single.ID, other.ID)

	added, grouped := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := env.items.AddItemCopies(env.ctx, service.AddItemCopiesInput{UserID: env.userID, ItemID: single.ID, Count: 1})
		added <- err
	}()
	env.waitForLockWaiters(t, 1)
	go func() {
		_, err := env.items.GroupItemsAsCopies(env.ctx, service.GroupCopiesInput{ItemIDs: []uuid.UUID{other.ID, single.ID}})
		grouped <- err
	}()
	env.waitForLockWaiters(t, 2)
	require.NoError(t, lock.Commit(t.Context()))

	require.NoError(t, <-added)
	require.NoError(t, <-grouped)
	got, err := env.items.GetItem(env.ctx, single.ID)
	require.NoError(t, err)
	copies, err := env.items.ListCopies(env.ctx, got.GroupID)
	require.NoError(t, err)
	assert.Len(t, copies, 3)
}

func TestIntegrationItemCopies_GroupRetriesWhenAKeyMoves(t *testing.T) {
	t.Parallel()

	env := newCopyRaceEnv(t)
	first := env.create(t, "Grey marl tee", 1)
	second := env.create(t, "Grey marl tee", 1)
	elsewhere := env.create(t, "Grey marl tee", 2)
	lock := env.holdGroupLocks(t, first.ID, second.ID)

	grouped := make(chan error, 1)
	go func() {
		_, err := env.items.GroupItemsAsCopies(env.ctx, service.GroupCopiesInput{ItemIDs: []uuid.UUID{first.ID, second.ID}})
		grouped <- err
	}()
	env.waitForLockWaiters(t, 1)
	_, err := lock.Exec(t.Context(), `UPDATE items SET group_id = $1 WHERE id = $2`, *elsewhere.GroupID, second.ID)
	require.NoError(t, err)
	require.NoError(t, lock.Commit(t.Context()))

	require.NoError(t, <-grouped)
	got, err := env.items.GetItem(env.ctx, first.ID)
	require.NoError(t, err)
	copies, err := env.items.ListCopies(env.ctx, got.GroupID)
	require.NoError(t, err)
	assert.Len(t, copies, 4, "the retry pulls in the group the second item moved to")
}

func TestIntegrationItemCopies_MarkAsCopyKeepsTheCap(t *testing.T) {
	t.Parallel()

	env := newCopyRaceEnv(t)
	group := env.create(t, "Navy socks", service.MaxCopies-1)
	a := env.create(t, "Navy socks", 1)
	b := env.create(t, "Navy socks", 1)

	results := make(chan error, 2)
	for _, item := range []service.Item{a, b} {
		go func() {
			_, err := env.items.MarkAsCopy(env.ctx, service.MarkAsCopyInput{ItemID: item.ID, OfItemID: group.ID})
			results <- err
		}()
	}

	errs := []error{<-results, <-results}
	failed := 0
	for _, err := range errs {
		if err != nil {
			require.ErrorIs(t, err, service.ErrTooManyCopies)
			failed++
		}
	}
	assert.Equal(t, 1, failed, "only one look-alike fits under the cap")
	copies, err := env.items.ListCopies(env.ctx, group.GroupID)
	require.NoError(t, err)
	assert.Len(t, copies, service.MaxCopies)
}

func TestIntegrationItemCopies_PublishTakesDraftCopiesAlong(t *testing.T) {
	t.Parallel()

	env := newCopyRaceEnv(t)
	draft, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Navy socks", Category: "Tops", Quantity: 3, IsDraft: true})
	require.NoError(t, err)
	other, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Grey socks", Category: "Tops", IsDraft: true})
	require.NoError(t, err)

	require.NoError(t, env.items.PublishItem(env.ctx, draft.ID))

	copies, err := env.items.ListCopies(env.ctx, draft.GroupID)
	require.NoError(t, err)
	require.Len(t, copies, 3)
	for _, c := range copies {
		assert.False(t, c.IsDraft)
	}
	untouched, err := env.items.GetItem(env.ctx, other.ID)
	require.NoError(t, err)
	assert.True(t, untouched.IsDraft, "drafts outside the group stay drafts")
}

type copyRaceEnv struct {
	owner  *pgxpool.Pool
	items  *service.ItemService
	userID uuid.UUID
	ctx    context.Context
}

func newCopyRaceEnv(t *testing.T) copyRaceEnv {
	t.Helper()

	wear := setupWearStore(t)
	userID := createUser(t, wear.pool)
	return copyRaceEnv{owner: wear.owner, items: wear.items, userID: userID, ctx: authContext(t.Context(), userID)}
}

func (e copyRaceEnv) create(t *testing.T, name string, quantity int) service.Item {
	t.Helper()

	item, err := e.items.CreateItem(e.ctx, e.userID, service.CreateItemInput{Name: name, Category: "Tops", Quantity: quantity})
	require.NoError(t, err)
	return item
}

func (e copyRaceEnv) holdGroupLocks(t *testing.T, keys ...uuid.UUID) pgx.Tx {
	t.Helper()

	tx, err := e.owner.Begin(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) })
	for _, key := range keys {
		_, err := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1::text || ':item_group:' || $2::uuid::text, 0))`, e.userID.String(), key)
		require.NoError(t, err)
	}
	return tx
}

func (e copyRaceEnv) waitForLockWaiters(t *testing.T, n int) {
	t.Helper()

	require.Eventually(t, func() bool {
		var waiting int
		err := e.owner.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&waiting)
		return err == nil && waiting >= n
	}, 10*time.Second, 20*time.Millisecond)
}
