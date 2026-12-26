package store_test

import (
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_WornDayKeepsLoggedItems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		status       service.OutfitDayStatus
		swap         bool
		confirm      bool
		replan       bool
		dropSnapshot bool
		want         []string
	}{
		{name: "worn day keeps the items it was logged with", status: service.OutfitDayWorn, want: []string{"shirt", "jeans"}},
		{name: "worn day keeps its swapped items", status: service.OutfitDayWorn, swap: true, want: []string{"shirt", "chinos"}},
		{name: "planned day follows the outfit", status: service.OutfitDayPlanned, want: []string{"shirt", "jacket"}},
		{name: "confirmed day keeps the items it was confirmed with", status: service.OutfitDayPlanned, confirm: true, want: []string{"shirt", "jeans"}},
		{name: "confirmed swapped day keeps the swap", status: service.OutfitDayPlanned, swap: true, confirm: true, want: []string{"shirt", "chinos"}},
		{name: "worn day put back to planned follows the outfit again", status: service.OutfitDayWorn, replan: true, want: []string{"shirt", "jacket"}},
		{name: "worn day without a snapshot falls back to the outfit", status: service.OutfitDayWorn, dropSnapshot: true, want: []string{"shirt", "jacket"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			items := map[string]service.Item{}
			for _, name := range []string{"shirt", "jeans", "jacket", "chinos"} {
				items[name] = createItem(t, ctx, env.items, userID)
			}
			work := createOutfitWith(t, ctx, db.New(env.pool), userID, "Work", items["shirt"].ID, items["jeans"].ID)
			day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

			_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: work.ID, Status: tt.status})
			require.NoError(t, err)
			if tt.swap {
				_, err = env.wear.SetOutfitDayItems(ctx, day, []uuid.UUID{items["shirt"].ID, items["chinos"].ID})
				require.NoError(t, err)
			}
			if tt.confirm {
				_, err = env.wear.ConfirmOutfitDay(ctx, day)
				require.NoError(t, err)
			}
			if tt.replan {
				_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: work.ID, Status: service.OutfitDayPlanned})
				require.NoError(t, err)
			}
			if tt.dropSnapshot {
				_, err = env.owner.Exec(t.Context(), "DELETE FROM outfit_day_worn_items WHERE user_id = $1", userID)
				require.NoError(t, err)
			}

			replaceOutfitItems(t, env, work.ID, items["shirt"].ID, items["jacket"].ID)

			want := make([]uuid.UUID, len(tt.want))
			for i, name := range tt.want {
				want[i] = items[name].ID
			}
			assert.Equal(t, want, dayItemIDs(t, env, ctx, day))
		})
	}
}

func TestIntegrationWearStore_WornSnapshotFollowsDayEdits(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	shorts := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", tee.ID, jeans.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", tee.ID, shorts.ID)
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	_, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(day, gym.ID))
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{tee.ID, shorts.ID}, dayItemIDs(t, env, ctx, day), "changing a worn day's outfit logs the new outfit")

	replaceOutfitItems(t, env, gym.ID, tee.ID)
	_, err = env.wear.SetOutfitDay(ctx, worn(day, gym.ID))
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{tee.ID, shorts.ID}, dayItemIDs(t, env, ctx, day), "re-saving the same outfit keeps what was logged")
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, jeans.ID: 0, shorts.ID: 1})

	require.NoError(t, env.wear.ClearOutfitDay(ctx, day))
	var left int
	require.NoError(t, env.owner.QueryRow(t.Context(), "SELECT count(*) FROM outfit_day_worn_items WHERE user_id = $1", userID).Scan(&left))
	assert.Zero(t, left, "clearing the day drops its snapshot")
}

func TestIntegrationWearStore_DeleteWearLeavesCalendarDay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		dropSnapshot bool
		manual       bool
		want         []string
		wantShirt    int
	}{
		{name: "calendar wear drops the item from the day", want: []string{"jeans"}, wantShirt: 0},
		{name: "day without a snapshot drops the item too", dropSnapshot: true, want: []string{"jeans"}, wantShirt: 0},
		{name: "manual wear on the same day leaves the day alone", manual: true, want: []string{"shirt", "jeans"}, wantShirt: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			items := map[string]service.Item{"shirt": createItem(t, ctx, env.items, userID), "jeans": createItem(t, ctx, env.items, userID)}
			work := createOutfitWith(t, ctx, db.New(env.pool), userID, "Work", items["shirt"].ID, items["jeans"].ID)
			day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
			_, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
			require.NoError(t, err)
			if tt.dropSnapshot {
				_, err = env.owner.Exec(t.Context(), "DELETE FROM outfit_day_worn_items WHERE user_id = $1", userID)
				require.NoError(t, err)
			}
			if tt.manual {
				_, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: items["shirt"].ID, WornOn: day, Source: service.WearSourceManual})
				require.NoError(t, err)
			}
			source := service.WearSourceCalendar
			if tt.manual {
				source = service.WearSourceManual
			}
			events, err := env.wear.ListItemWearEvents(ctx, items["shirt"].ID)
			require.NoError(t, err)
			idx := slices.IndexFunc(events, func(e service.WearEvent) bool { return e.Source == source })
			require.GreaterOrEqual(t, idx, 0)

			_, err = env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: items["shirt"].ID, WearID: events[idx].ID})
			require.NoError(t, err)

			want := make([]uuid.UUID, len(tt.want))
			for i, name := range tt.want {
				want[i] = items[name].ID
			}
			assert.Equal(t, want, dayItemIDs(t, env, ctx, day))
			assertNamedWears(t, env, ctx, items, map[string]int{"shirt": tt.wantShirt, "jeans": 1})
		})
	}
}

func replaceOutfitItems(t *testing.T, env wearStoreEnv, outfitID uuid.UUID, itemIDs ...uuid.UUID) {
	t.Helper()

	_, err := env.owner.Exec(t.Context(), "DELETE FROM outfit_items WHERE outfit_id = $1", outfitID)
	require.NoError(t, err)
	for i, id := range itemIDs {
		_, err = env.owner.Exec(t.Context(), "INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, $3)", outfitID, id, i)
		require.NoError(t, err)
	}
}
