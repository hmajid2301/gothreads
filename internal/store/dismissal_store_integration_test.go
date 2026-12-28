package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/visual"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationDismissalStore(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	dismissals := store.NewDismissalStore(db.New(env.pool))
	a := createItem(t, ctx, env.items, userID)
	b := createItem(t, ctx, env.items, userID)
	c := createItem(t, ctx, env.items, userID)
	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	strangerItem := createItem(t, strangerCtx, env.items, strangerID)

	tests := []struct {
		name string
		act  func() error
	}{
		{name: "stores a pair", act: func() error {
			return dismissals.DismissDuplicate(ctx, visual.DismissInput{ItemID: a.ID, OtherItemID: b.ID})
		}},
		{name: "the reverse pair is the same row", act: func() error {
			return dismissals.DismissDuplicate(ctx, visual.DismissInput{ItemID: b.ID, OtherItemID: a.ID})
		}},
		{name: "another user's item is ignored", act: func() error {
			return dismissals.DismissDuplicate(ctx, visual.DismissInput{ItemID: a.ID, OtherItemID: strangerItem.ID})
		}},
		{name: "a stranger can't dismiss your pair", act: func() error {
			return dismissals.DismissDuplicate(strangerCtx, visual.DismissInput{ItemID: a.ID, OtherItemID: c.ID})
		}},
	}
	for _, tt := range tests {
		require.NoError(t, tt.act(), tt.name)
	}

	got, err := dismissals.ListDismissedWith(ctx, a.ID)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{b.ID}, got)
	got, err = dismissals.ListDismissedWith(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{a.ID}, got)
	assert.Equal(t, 1, countRows(t, env.owner, "item_duplicate_dismissals", userID))
	got, err = dismissals.ListDismissedWith(strangerCtx, a.ID)
	require.NoError(t, err)
	assert.Empty(t, got, "RLS hides other users' dismissals")

	_, err = env.pool.Exec(strangerCtx, `INSERT INTO item_duplicate_dismissals (user_id, item_id, other_item_id) VALUES ($1, LEAST($2::uuid, $3::uuid), GREATEST($2::uuid, $3::uuid))`, userID, a.ID, c.ID)
	require.Error(t, err, "RLS refuses a row for another user")

	copyOfA, err := env.items.CloneItem(ctx, userID, a.ID)
	require.NoError(t, err)
	got, err = dismissals.ListDismissedWith(ctx, copyOfA.ID)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{b.ID}, got, "a dismissal on one copy covers the whole group")

	require.NoError(t, env.items.DeleteItem(ctx, b.ID))
	assert.Equal(t, 0, countRows(t, env.owner, "item_duplicate_dismissals", userID), "deleting an item drops its dismissals")
}
