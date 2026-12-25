package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemInWashSince(t *testing.T) {
	t.Parallel()

	washedOn := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	setSingle := func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error {
		_, err := env.items.SetItemInWash(ctx, id, true)
		return err
	}
	setBulk := func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error {
		_, err := store.NewItemBulkStore(db.New(env.pool)).BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkInWash, IDs: []uuid.UUID{id}})
		return err
	}

	tests := []struct {
		name  string
		set   func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error
		clear func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error
	}{
		{
			name: "set in wash then take out",
			set:  setSingle,
			clear: func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error {
				_, err := env.items.SetItemInWash(ctx, id, false)
				return err
			},
		},
		{
			name: "set in wash then mark washed",
			set:  setSingle,
			clear: func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error {
				_, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: id, WashedOn: washedOn})
				return err
			},
		},
		{
			name: "bulk in wash then bulk mark washed",
			set:  setBulk,
			clear: func(ctx context.Context, env wearStoreEnv, id uuid.UUID) error {
				_, err := store.NewItemBulkStore(db.New(env.pool)).BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{id}, WashedOn: washedOn})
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
			assert.Nil(t, inWashSince(t, env, item.ID), "a new item isn't in the wash")

			require.NoError(t, tt.set(ctx, env, item.ID))

			first := inWashSince(t, env, item.ID)
			require.NotNil(t, first)
			assert.WithinDuration(t, time.Now(), *first, time.Minute)

			require.NoError(t, setSingle(ctx, env, item.ID))
			require.NoError(t, setBulk(ctx, env, item.ID))

			again := inWashSince(t, env, item.ID)
			require.NotNil(t, again)
			assert.True(t, first.Equal(*again), "putting it in the wash again keeps the first date")

			_ = tt.clear(strangerCtx, env, item.ID)

			assert.NotNil(t, inWashSince(t, env, item.ID), "a stranger can't take it out of the wash")

			require.NoError(t, tt.clear(ctx, env, item.ID))

			assert.Nil(t, inWashSince(t, env, item.ID))
		})
	}
}

func TestIntegrationItemInWashSinceMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261225230000)
	userID := createUser(t, pool)
	washingID, cleanID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO items (id, user_id, name, category, in_wash) VALUES ($1, $2, 'Shirt', 'Tops', true), ($3, $2, 'Jeans', 'Bottoms', false)`,
		washingID, userID, cleanID)
	require.NoError(t, err)

	gothreadstest.MigrateUpTo(t, pool, 20261225230001)

	var washing, clean *time.Time
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT in_wash_since FROM items WHERE id = $1`, washingID).Scan(&washing))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT in_wash_since FROM items WHERE id = $1`, cleanID).Scan(&clean))
	require.NotNil(t, washing)
	assert.WithinDuration(t, time.Now(), *washing, time.Minute)
	assert.Nil(t, clean)
}

func inWashSince(t *testing.T, env wearStoreEnv, itemID uuid.UUID) *time.Time {
	t.Helper()

	var since *time.Time
	require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT in_wash_since FROM items WHERE id = $1`, itemID).Scan(&since))
	return since
}
