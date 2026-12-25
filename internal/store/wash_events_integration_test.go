package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationWashEvents(t *testing.T) {
	t.Parallel()

	firstWash := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	secondWash := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		wash        func(t *testing.T, env wearStoreEnv, in washInput) error
		strangerErr error
	}{
		{
			name:        "mark washed",
			strangerErr: service.ErrNotFound,
			wash: func(t *testing.T, env wearStoreEnv, in washInput) error {
				t.Helper()
				for _, id := range in.ids {
					if _, err := env.wear.MarkItemWashed(in.ctx, service.MarkWashedInput{ItemID: id, WashedOn: in.on}); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			name: "bulk mark washed",
			wash: func(t *testing.T, env wearStoreEnv, in washInput) error {
				t.Helper()
				_, err := store.NewItemBulkStore(db.New(env.pool)).BulkUpdateItems(in.ctx, service.BulkItemsInput{Action: service.BulkWashed, IDs: in.ids, WashedOn: in.on})
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			item := createItem(t, ctx, env.items, userID)
			strangerID := createUser(t, env.pool)
			strangerCtx := authContext(t.Context(), strangerID)
			theirs := createItem(t, strangerCtx, env.items, strangerID)
			_, err := env.owner.Exec(t.Context(), `UPDATE items SET wears_since_wash = 3, in_wash = true WHERE id = $1`, item.ID)
			require.NoError(t, err)

			require.NoError(t, tt.wash(t, env, washInput{ctx: ctx, ids: []uuid.UUID{item.ID}, on: firstWash}))

			assert.Equal(t, []washRow{{WashedOn: firstWash, WearsBefore: 3}}, washRows(t, env, item.ID))
			got, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, 0, got.Laundry.WearsSinceWash)
			assert.False(t, got.InWash, "washing takes the item out of the basket")

			require.NoError(t, tt.wash(t, env, washInput{ctx: ctx, ids: []uuid.UUID{item.ID}, on: secondWash}))

			assert.Equal(t, []washRow{{WashedOn: firstWash, WearsBefore: 3}, {WashedOn: secondWash, WearsBefore: 0}}, washRows(t, env, item.ID),
				"a clean item still logs a wash")

			err = tt.wash(t, env, washInput{ctx: strangerCtx, ids: []uuid.UUID{item.ID}, on: secondWash})
			if tt.strangerErr != nil {
				require.ErrorIs(t, err, tt.strangerErr)
			} else {
				require.NoError(t, err)
			}

			assert.Len(t, washRows(t, env, item.ID), 2, "a stranger can't wash someone else's item")
			assert.Equal(t, 0, visibleWashEvents(t, strangerCtx, env), "RLS hides other users' wash events")
			assert.Equal(t, 2, visibleWashEvents(t, ctx, env))
			assert.Empty(t, washRows(t, env, theirs.ID))
		})
	}
}

func TestIntegrationWashEvents_BulkSkipsOtherUsersItems(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	mine := createItem(t, ctx, env.items, userID)
	strangerID := createUser(t, env.pool)
	theirs := createItem(t, authContext(t.Context(), strangerID), env.items, strangerID)
	washedOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	res, err := store.NewItemBulkStore(db.New(env.pool)).BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{mine.ID, theirs.ID}, WashedOn: washedOn})

	require.NoError(t, err)
	assert.Equal(t, 1, res.Count)
	assert.Equal(t, []washRow{{WashedOn: washedOn, WearsBefore: 0}}, washRows(t, env, mine.ID))
	assert.Empty(t, washRows(t, env, theirs.ID))
}

type washInput struct {
	ctx context.Context
	ids []uuid.UUID
	on  time.Time
}

type washRow struct {
	WashedOn    time.Time
	WearsBefore int
}

func washRows(t *testing.T, env wearStoreEnv, itemID uuid.UUID) []washRow {
	t.Helper()

	rows, err := env.owner.Query(t.Context(), `SELECT washed_on, wears_before FROM wash_events WHERE item_id = $1 ORDER BY washed_on, created_at`, itemID)
	require.NoError(t, err)
	defer rows.Close()
	var out []washRow
	for rows.Next() {
		var r washRow
		require.NoError(t, rows.Scan(&r.WashedOn, &r.WearsBefore))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

func visibleWashEvents(t *testing.T, ctx context.Context, env wearStoreEnv) int {
	t.Helper()

	var n int
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT count(*) FROM wash_events`).Scan(&n))
	return n
}
