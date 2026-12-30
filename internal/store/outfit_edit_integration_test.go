package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitEditStore_EditSyncsWornDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		edit      []string
		unsaved   bool
		wantDays  int
		wantWears map[string]int
	}{
		{name: "adding a piece adds a wear on every worn day", edit: []string{"tee", "jeans", "boots"}, wantDays: 2, wantWears: map[string]int{"tee": 2, "jeans": 2, "boots": 2, "chinos": 0}},
		{name: "swapping a piece moves the wears", edit: []string{"tee", "chinos"}, wantDays: 2, wantWears: map[string]int{"tee": 2, "jeans": 0, "boots": 0, "chinos": 2}},
		{name: "editing an unsaved outfit updates its days the same way", edit: []string{"tee", "jeans", "boots"}, unsaved: true, wantDays: 2, wantWears: map[string]int{"tee": 2, "jeans": 2, "boots": 2, "chinos": 0}},
		{name: "reordering pieces leaves the wears alone", edit: []string{"jeans", "tee"}, wantDays: 0, wantWears: map[string]int{"tee": 2, "jeans": 2, "boots": 0, "chinos": 0}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			items := map[string]service.Item{}
			for _, name := range []string{"tee", "jeans", "boots", "chinos"} {
				items[name] = createItem(t, ctx, env.items, userID)
			}
			errands, err := db.New(env.pool).CreateOutfit(ctx, db.CreateOutfitParams{
				UserID: userID, Name: "Navy Errands", ItemIds: []uuid.UUID{items["tee"].ID, items["jeans"].ID}, Tags: []string{}, Seasons: []string{}, Unsaved: tt.unsaved,
			})
			require.NoError(t, err)
			mon, tue := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
			for _, day := range []time.Time{mon, tue} {
				_, err := env.wear.SetOutfitDay(ctx, worn(day, errands.ID))
				require.NoError(t, err)
			}
			planned := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
			_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: planned, OutfitID: errands.ID, Status: service.OutfitDayPlanned})
			require.NoError(t, err)
			editor := store.NewOutfitEditStore(env.pool)
			ids := namedIDs(items, tt.edit)

			_, synced, err := editor.EditOutfit(ctx, editParams(errands.ID, ids))

			require.NoError(t, err)
			assert.ElementsMatch(t, []uuid.UUID{items["tee"].ID, items["jeans"].ID}, synced.PreviousItemIDs)
			assert.Len(t, synced.Days, tt.wantDays)
			assertNamedWears(t, env, ctx, items, tt.wantWears)
			assert.ElementsMatch(t, ids, dayItemIDs(t, env, ctx, mon))
			assert.ElementsMatch(t, ids, dayItemIDs(t, env, ctx, planned), "planned days follow the outfit without wears")

			restored, err := editor.RestoreOutfitItems(ctx, service.RestoreOutfitItemsInput{OutfitID: errands.ID, ItemIDs: synced.PreviousItemIDs})

			require.NoError(t, err)
			assert.Len(t, restored.Days, tt.wantDays)
			assertNamedWears(t, env, ctx, items, map[string]int{"tee": 2, "jeans": 2, "boots": 0, "chinos": 0})
			assert.Equal(t, synced.PreviousItemIDs, outfitItemIDs(t, env, errands.ID), "undo puts the pieces back in order")
			assert.Equal(t, 4, countCalendarWears(t, env, userID))
		})
	}
}

func TestIntegrationOutfitEditStore_KeepsAWearCountedOncePerDay(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee, jeans, boots := createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID)
	errands := createOutfitWith(t, ctx, db.New(env.pool), userID, "Navy Errands", tee.ID, jeans.ID)
	gym := createOutfitWith(t, ctx, db.New(env.pool), userID, "Gym", boots.ID)
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ctx, worn(day, errands.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: gym.ID, Status: service.OutfitDayWorn, Append: true})
	require.NoError(t, err)
	editor := store.NewOutfitEditStore(env.pool)

	_, _, err = editor.EditOutfit(ctx, editParams(errands.ID, []uuid.UUID{tee.ID, jeans.ID, boots.ID}))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, jeans.ID: 1, boots.ID: 1})

	_, err = editor.RestoreOutfitItems(ctx, service.RestoreOutfitItemsInput{OutfitID: errands.ID, ItemIDs: []uuid.UUID{tee.ID, jeans.ID}})
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, jeans.ID: 1, boots.ID: 1})
}

func TestIntegrationOutfitEditStore_Errors(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee := createItem(t, ctx, env.items, userID)
	errands := createOutfitWith(t, ctx, db.New(env.pool), userID, "Navy Errands", tee.ID)
	_, err := env.wear.SetOutfitDay(ctx, worn(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), errands.ID))
	require.NoError(t, err)
	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	strangerItem := createItem(t, strangerCtx, env.items, strangerID)
	editor := store.NewOutfitEditStore(env.pool)

	_, err = editor.RestoreOutfitItems(strangerCtx, service.RestoreOutfitItemsInput{OutfitID: errands.ID, ItemIDs: []uuid.UUID{strangerItem.ID}})
	require.ErrorIs(t, err, service.ErrNotFound, "another user's outfit")
	_, err = editor.RestoreOutfitItems(ctx, service.RestoreOutfitItemsInput{OutfitID: errands.ID, ItemIDs: []uuid.UUID{tee.ID, strangerItem.ID}})
	require.ErrorIs(t, err, service.ErrNotFound, "another user's piece")
	_, _, err = editor.EditOutfit(strangerCtx, editParams(errands.ID, []uuid.UUID{strangerItem.ID}))
	require.ErrorIs(t, err, service.ErrNotFound)
	_, _, err = editor.EditOutfit(ctx, editParams(errands.ID, []uuid.UUID{tee.ID, strangerItem.ID}))
	require.ErrorIs(t, err, service.ErrNotFound, "another user's piece can't join the outfit")
	assert.Equal(t, []uuid.UUID{tee.ID}, outfitItemIDs(t, env, errands.ID))
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1})
}

func TestIntegrationOutfitItemAppender_SyncsWornDays(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee, boots := createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID)
	errands := createOutfitWith(t, ctx, db.New(env.pool), userID, "Navy Errands", tee.ID)
	_, err := env.wear.SetOutfitDay(ctx, worn(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), errands.ID))
	require.NoError(t, err)

	require.NoError(t, store.NewOutfitItemAppender(db.New(env.pool)).AddItemToOutfit(ctx, errands.ID, boots.ID))

	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, boots.ID: 1})
}

func editParams(outfitID uuid.UUID, itemIDs []uuid.UUID) db.UpdateOutfitParams {
	positions := make([]int32, len(itemIDs))
	for i := range itemIDs {
		positions[i] = int32(i)
	}
	return db.UpdateOutfitParams{ID: outfitID, Name: "Navy Errands", Tags: []string{}, Seasons: []string{}, ItemIds: itemIDs, Positions: positions}
}
