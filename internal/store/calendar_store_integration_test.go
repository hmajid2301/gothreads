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

func TestIntegrationWearStore_SetOutfitDay(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, jeans.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", shirt.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	od, err := env.wear.SetOutfitDay(ctx, day, work.ID)
	require.NoError(t, err)
	assert.Equal(t, service.OutfitDay{Day: day, OutfitID: work.ID, OutfitName: "Work"}, od)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	_, err = env.wear.SetOutfitDay(ctx, day, work.ID)
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	_, err = env.wear.SetOutfitDay(ctx, day, gym.ID)
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 2, jeans.ID: 1})

	days, err := env.wear.ListOutfitDays(ctx, day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Equal(t, []service.OutfitDay{{Day: day, OutfitID: gym.ID, OutfitName: "Gym"}}, days)

	require.NoError(t, env.wear.ClearOutfitDay(ctx, day))
	days, err = env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	assert.Empty(t, days)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 2, jeans.ID: 1})

	var calendarWears int
	require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT count(*) FROM wear_history WHERE user_id = $1 AND source = 'calendar'`, userID).Scan(&calendarWears))
	assert.Equal(t, 3, calendarWears)
}

func TestIntegrationWearStore_SetOutfitDayOtherUsersOutfit(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	outfit := createOutfitWith(t, ownerCtx, outfits, ownerID, "Mine", item.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		outfitID uuid.UUID
	}{
		{name: "outfit owned by another user", outfitID: outfit.ID},
		{name: "outfit does not exist", outfitID: uuid.Must(uuid.NewV7())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strangerCtx := authContext(t.Context(), createUser(t, env.pool))

			_, err := env.wear.SetOutfitDay(strangerCtx, day, tt.outfitID)
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}

	assertWears(t, env, ownerCtx, map[uuid.UUID]int{item.ID: 0})
	days, err := env.wear.ListOutfitDays(ownerCtx, day, day)
	require.NoError(t, err)
	assert.Empty(t, days)
}

func createOutfitWith(t *testing.T, ctx context.Context, outfits *store.OutfitStore, userID uuid.UUID, name string, itemIDs ...uuid.UUID) service.Outfit {
	t.Helper()

	outfit, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: name})
	require.NoError(t, err)
	for _, id := range itemIDs {
		require.NoError(t, outfits.AddItemToOutfit(ctx, service.AddItemToOutfitParams{OutfitID: outfit.ID, ItemID: id}))
	}
	return outfit
}

func assertWears(t *testing.T, env wearStoreEnv, ctx context.Context, want map[uuid.UUID]int) {
	t.Helper()

	for id, count := range want {
		got, err := env.items.GetItem(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, count, got.WearCount, "wear_count for %s", id)
		assert.Equal(t, count, got.Laundry.WearsSinceWash, "wears_since_wash for %s", id)
	}
}
