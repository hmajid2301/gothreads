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

	od, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	assert.Equal(t, service.OutfitDay{Day: day, OutfitID: work.ID, OutfitName: "Work", Status: service.OutfitDayWorn}, od)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	_, err = env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	_, err = env.wear.SetOutfitDay(ctx, worn(day, gym.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 0})

	days, err := env.wear.ListOutfitDays(ctx, day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Equal(t, []service.OutfitDay{{Day: day, OutfitID: gym.ID, OutfitName: "Gym", Status: service.OutfitDayWorn, Items: []service.Item{{ID: shirt.ID, Name: shirt.Name, Category: shirt.Category, ImageURL: shirt.ImageURL}}}}, days)

	require.NoError(t, env.wear.ClearOutfitDay(ctx, day))
	days, err = env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	assert.Empty(t, days)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 0, jeans.ID: 0})
	assert.Equal(t, 0, countCalendarWears(t, env, userID))
}

func TestIntegrationWearStore_ClearOutfitDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		status         service.OutfitDayStatus
		manualSameDay  bool
		otherWornDay   bool
		removeJeans    bool
		washAfter      bool
		wantShirt      int
		wantJeans      int
		wantSinceWash  int
		wantCalendar   int
		wantManualKept bool
	}{
		{name: "worn day removes its calendar wears", status: service.OutfitDayWorn, wantShirt: 0, wantJeans: 0},
		{name: "planned day leaves wears alone", status: service.OutfitDayPlanned, otherWornDay: true, wantShirt: 1, wantJeans: 1, wantSinceWash: 1, wantCalendar: 2},
		{name: "manual wear on the same day is kept", status: service.OutfitDayWorn, manualSameDay: true, wantShirt: 1, wantJeans: 0, wantSinceWash: 1, wantManualKept: true},
		{name: "other worn days are kept", status: service.OutfitDayWorn, otherWornDay: true, wantShirt: 1, wantJeans: 1, wantSinceWash: 1, wantCalendar: 2},
		{name: "item removed from the outfit since is still corrected", status: service.OutfitDayWorn, removeJeans: true, wantShirt: 0, wantJeans: 0},
		{name: "wears since wash never goes below zero", status: service.OutfitDayWorn, washAfter: true, wantShirt: 0, wantJeans: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			outfits := store.NewOutfitStore(db.New(env.pool))
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			shirt := createItem(t, ctx, env.items, userID)
			jeans := createItem(t, ctx, env.items, userID)
			work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, jeans.ID)

			if tt.status == service.OutfitDayWorn {
				_, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
				require.NoError(t, err)
			} else {
				_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: work.ID, Status: service.OutfitDayPlanned})
				require.NoError(t, err)
			}
			if tt.otherWornDay {
				_, err := env.wear.SetOutfitDay(ctx, worn(day.AddDate(0, 0, -1), work.ID))
				require.NoError(t, err)
			}
			if tt.manualSameDay {
				_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: shirt.ID, WornOn: day, Source: service.WearSourceManual})
				require.NoError(t, err)
			}
			if tt.removeJeans {
				_, err := outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: work.ID, Name: "Work", ItemIDs: []uuid.UUID{shirt.ID}})
				require.NoError(t, err)
			}
			if tt.washAfter {
				_, err := env.wear.MarkItemWashed(ctx, shirt.ID)
				require.NoError(t, err)
			}

			require.NoError(t, env.wear.ClearOutfitDay(ctx, day))

			days, err := env.wear.ListOutfitDays(ctx, day, day)
			require.NoError(t, err)
			assert.Empty(t, days)

			gotShirt, err := env.items.GetItem(ctx, shirt.ID)
			require.NoError(t, err)
			gotJeans, err := env.items.GetItem(ctx, jeans.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantShirt, gotShirt.WearCount)
			assert.Equal(t, tt.wantSinceWash, gotShirt.Laundry.WearsSinceWash)
			assert.Equal(t, tt.wantJeans, gotJeans.WearCount)
			assert.Equal(t, tt.wantCalendar, countCalendarWears(t, env, userID))

			events, err := env.wear.ListItemWearEvents(ctx, shirt.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantManualKept, len(events) == 1 && events[0].Source == service.WearSourceManual)
		})
	}
}

func TestIntegrationWearStore_ClearOutfitDayOtherUser(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	outfit := createOutfitWith(t, ownerCtx, outfits, ownerID, "Mine", item.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ownerCtx, worn(day, outfit.ID))
	require.NoError(t, err)

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	require.NoError(t, env.wear.ClearOutfitDay(strangerCtx, day))

	assertWears(t, env, ownerCtx, map[uuid.UUID]int{item.ID: 1})
	assert.Equal(t, 1, countCalendarWears(t, env, ownerID))
}

func TestIntegrationWearStore_SetOutfitDayPlanned(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", shirt.ID)
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	planned := func(outfitID uuid.UUID) service.SetOutfitDayParams {
		return service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayPlanned}
	}

	tests := []struct {
		name      string
		params    service.SetOutfitDayParams
		wantWears int
	}{
		{name: "planning logs no wear", params: planned(work.ID), wantWears: 0},
		{name: "re-planning another outfit logs no wear", params: planned(gym.ID), wantWears: 0},
		{name: "saving the planned outfit as worn logs once", params: worn(day, gym.ID), wantWears: 1},
		{name: "saving it as worn again logs nothing", params: worn(day, gym.ID), wantWears: 1},
	}

	for _, tt := range tests {
		od, err := env.wear.SetOutfitDay(ctx, tt.params)
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.params.Status, od.Status, tt.name)
		assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: tt.wantWears})
	}

	days, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	assert.Equal(t, []service.OutfitDay{{Day: day, OutfitID: gym.ID, OutfitName: "Gym", Status: service.OutfitDayWorn, Items: []service.Item{{ID: shirt.ID, Name: shirt.Name, Category: shirt.Category, ImageURL: shirt.ImageURL}}}}, days)
}

func TestIntegrationWearStore_ConfirmOutfitDay(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, jeans.ID)
	plannedDay := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	wornDay := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	emptyDay := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: plannedDay, OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(wornDay, work.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	tests := []struct {
		name      string
		ctx       context.Context
		day       time.Time
		wantErr   error
		wantWears int
	}{
		{name: "confirming a planned day logs its wears", ctx: ctx, day: plannedDay, wantWears: 2},
		{name: "confirming it again is not found", ctx: ctx, day: plannedDay, wantErr: service.ErrNotFound, wantWears: 2},
		{name: "an already worn day is not found", ctx: ctx, day: wornDay, wantErr: service.ErrNotFound, wantWears: 2},
		{name: "an empty day is not found", ctx: ctx, day: emptyDay, wantErr: service.ErrNotFound, wantWears: 2},
		{name: "another user's day is not found", ctx: authContext(t.Context(), createUser(t, env.pool)), day: plannedDay, wantErr: service.ErrNotFound, wantWears: 2},
	}

	for _, tt := range tests {
		od, err := env.wear.ConfirmOutfitDay(tt.ctx, tt.day)
		if tt.wantErr != nil {
			require.ErrorIs(t, err, tt.wantErr, tt.name)
		} else {
			require.NoError(t, err, tt.name)
			assert.Equal(t, service.OutfitDay{Day: tt.day, OutfitID: work.ID, OutfitName: "Work", Status: service.OutfitDayWorn}, od, tt.name)
		}
		assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: tt.wantWears, jeans.ID: tt.wantWears})
	}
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

			_, err := env.wear.SetOutfitDay(strangerCtx, worn(day, tt.outfitID))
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

func countCalendarWears(t *testing.T, env wearStoreEnv, userID uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT count(*) FROM wear_history WHERE user_id = $1 AND source = 'calendar'`, userID).Scan(&n))
	return n
}

func worn(day time.Time, outfitID uuid.UUID) service.SetOutfitDayParams {
	return service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}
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
