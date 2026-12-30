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

func TestIntegrationWearStore_DayShowsItsOutfit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status service.OutfitDayStatus
		swap   bool
		want   []string
	}{
		{name: "worn day shows the outfit's current pieces", status: service.OutfitDayWorn, want: []string{"shirt", "jacket"}},
		{name: "planned day shows the outfit's current pieces", status: service.OutfitDayPlanned, want: []string{"shirt", "jacket"}},
		{name: "a swapped day shows the outfit made for its pieces", status: service.OutfitDayWorn, swap: true, want: []string{"shirt", "chinos"}},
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
				_, err = env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: day}, items["shirt"].ID, items["chinos"].ID))
				require.NoError(t, err)
			}

			replaceOutfitItems(t, env, work.ID, items["shirt"].ID, items["jacket"].ID)

			assert.Equal(t, namedIDs(items, tt.want), dayItemIDs(t, env, ctx, day))
		})
	}
}

func TestIntegrationWearStore_DeleteWearFollowsCalendarDay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		manual     bool
		want       []string
		wantShirt  int
		wantMoved  bool
		wantCreate bool
	}{
		{name: "deleting a calendar wear moves the day to an outfit without it", want: []string{"jeans"}, wantMoved: true, wantCreate: true},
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
			source := service.WearSourceCalendar
			if tt.manual {
				_, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: items["shirt"].ID, WornOn: day, Source: service.WearSourceManual})
				require.NoError(t, err)
				source = service.WearSourceManual
			}
			events, err := env.wear.ListItemWearEvents(ctx, items["shirt"].ID)
			require.NoError(t, err)
			idx := slices.IndexFunc(events, func(e service.WearEvent) bool { return e.Source == source })
			require.GreaterOrEqual(t, idx, 0)

			_, err = env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: items["shirt"].ID, WearID: events[idx].ID})

			require.NoError(t, err)
			assert.Equal(t, namedIDs(items, tt.want), dayItemIDs(t, env, ctx, day))
			assertNamedWears(t, env, ctx, items, map[string]int{"shirt": tt.wantShirt, "jeans": 1})
			days, err := env.wear.ListOutfitDays(ctx, day, day)
			require.NoError(t, err)
			require.Len(t, days, 1)
			assert.Equal(t, tt.wantMoved, days[0].OutfitID != work.ID)
			assert.Equal(t, []uuid.UUID{items["shirt"].ID, items["jeans"].ID}, outfitItemIDs(t, env, work.ID), "the saved outfit is untouched")
			wantOutfits := 1
			if tt.wantCreate {
				wantOutfits = 2
			}
			assert.Equal(t, wantOutfits, countOutfits(t, env, userID))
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

func namedIDs(items map[string]service.Item, names []string) []uuid.UUID {
	ids := make([]uuid.UUID, len(names))
	for i, name := range names {
		ids[i] = items[name].ID
	}
	return ids
}
