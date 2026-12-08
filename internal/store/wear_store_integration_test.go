package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_CreateWearEvent(t *testing.T) {
	t.Parallel()

	wornOn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		input     func(itemID uuid.UUID) service.CreateWearEventInput
		wantNotes string
	}{
		{
			name: "manual event with notes",
			input: func(itemID uuid.UUID) service.CreateWearEventInput {
				return service.CreateWearEventInput{ItemID: itemID, WornOn: wornOn, Source: service.WearSourceManual, Notes: "office"}
			},
			wantNotes: "office",
		},
		{
			name: "calendar event without notes",
			input: func(itemID uuid.UUID) service.CreateWearEventInput {
				return service.CreateWearEventInput{ItemID: itemID, WornOn: wornOn, Source: service.WearSourceCalendar}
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

			input := tt.input(item.ID)
			event, err := env.wear.CreateWearEvent(ctx, input)
			require.NoError(t, err)

			assert.NotEqual(t, uuid.Nil, event.ID)
			assert.Equal(t, userID, event.UserID)
			assert.Equal(t, item.ID, event.ItemID)
			assert.True(t, wornOn.Equal(event.WornOn))
			assert.Equal(t, input.Source, event.Source)
			assert.Equal(t, tt.wantNotes, event.Notes)
			assert.False(t, event.CreatedAt.IsZero())
			assert.Equal(t, 1, event.WearCount)

			got, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, 1, got.WearCount)
		})
	}
}

func TestIntegrationWearStore_CreateWearEventIncrementsCount(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)

	for range 3 {
		_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{
			ItemID: item.ID,
			WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Source: service.WearSourceManual,
		})
		require.NoError(t, err)
	}

	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, got.WearCount)
	assert.Equal(t, service.Laundry{WearsSinceWash: 3, Threshold: 5}, got.Laundry)
}

func TestIntegrationWearStore_MarkItemWashed(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)

	_, err := env.pool.Exec(t.Context(), `UPDATE users SET laundry_threshold = 2 WHERE id = $1`, userID)
	require.NoError(t, err)
	_, err = env.pool.Exec(t.Context(), `UPDATE items SET price_minor = 5000, currency = 'GBP' WHERE id = $1`, item.ID)
	require.NoError(t, err)

	for range 2 {
		event, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{
			ItemID: item.ID,
			WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Source: service.WearSourceManual,
		})
		require.NoError(t, err)
		assert.Equal(t, 2, event.Laundry.Threshold)
		assert.Equal(t, &service.Money{Minor: 5000, Currency: "GBP"}, event.Price)
	}

	listed, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, service.Laundry{WearsSinceWash: 2, Threshold: 2}, listed[0].Laundry)

	laundry, err := env.wear.MarkItemWashed(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, service.Laundry{WearsSinceWash: 0, Threshold: 2}, laundry)

	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, got.WearCount, "lifetime wear count survives a wash")
	assert.Equal(t, 0, got.Laundry.WearsSinceWash)
}

func TestIntegrationWearStore_MarkItemWashedOtherUsersItem(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)

	tests := []struct {
		name   string
		itemID uuid.UUID
	}{
		{name: "item owned by another user", itemID: item.ID},
		{name: "item does not exist", itemID: uuid.Must(uuid.NewV7())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strangerCtx := authContext(t.Context(), createUser(t, env.pool))

			_, err := env.wear.MarkItemWashed(strangerCtx, tt.itemID)
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}
}

func TestIntegrationWearStore_CreateWearEventOtherUsersItem(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)

	tests := []struct {
		name   string
		itemID uuid.UUID
	}{
		{name: "item owned by another user", itemID: item.ID},
		{name: "item does not exist", itemID: uuid.Must(uuid.NewV7())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strangerCtx := authContext(t.Context(), createUser(t, env.pool))

			_, err := env.wear.CreateWearEvent(strangerCtx, service.CreateWearEventInput{
				ItemID: tt.itemID,
				WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
				Source: service.WearSourceManual,
			})
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}

	got, err := env.items.GetItem(ownerCtx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, got.WearCount)
}

type wearStoreEnv struct {
	pool  *pgxpool.Pool
	items *store.ItemStore
	wear  *store.WearStore
}

func setupWearStore(t *testing.T) wearStoreEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)

	return wearStoreEnv{
		pool:  pool,
		items: store.NewItemStore(queries),
		wear:  store.NewWearStore(queries),
	}
}

func createUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, id.String()+"@test.com", "Test User", "test-sub-"+id.String(), "test",
	)
	require.NoError(t, err)
	return id
}

func authContext(ctx context.Context, userID uuid.UUID) context.Context {
	return identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
}

func createItem(t *testing.T, ctx context.Context, items *store.ItemStore, userID uuid.UUID) service.Item {
	t.Helper()

	item, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Shirt", Category: "tops"})
	require.NoError(t, err)
	return item
}
