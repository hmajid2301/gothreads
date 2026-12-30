package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationUnsavedOutfitFilters(t *testing.T) {
	t.Parallel()

	f := setupUnsavedOutfit(t)
	day := f.day.AddDate(0, 0, 1)

	tests := []struct {
		name string
		list func() ([]service.Outfit, error)
		want []uuid.UUID
	}{
		{name: "the outfits list shows saved outfits", list: func() ([]service.Outfit, error) {
			return f.outfits.FilterOutfits(f.ctx, service.OutfitFilter{})
		}, want: []uuid.UUID{f.work}},
		{name: "the worn shelf shows unsaved outfits", list: func() ([]service.Outfit, error) {
			return f.outfits.FilterOutfits(f.ctx, service.OutfitFilter{Saved: service.OutfitsUnsaved})
		}, want: []uuid.UUID{f.unsaved}},
		{name: "insights see both", list: func() ([]service.Outfit, error) {
			return f.outfits.ListAllOutfits(f.ctx)
		}, want: []uuid.UUID{f.work, f.unsaved}},
		{name: "search skips unsaved outfits", list: func() ([]service.Outfit, error) {
			return f.outfits.SearchOutfits(f.ctx, "pieces", 10)
		}},
		{name: "an item's outfits skip unsaved ones", list: func() ([]service.Outfit, error) {
			return f.outfits.ListOutfitsForItem(f.ctx, f.chinos)
		}},
		{name: "filling empty days skips unsaved outfits", list: func() ([]service.Outfit, error) {
			return f.outfits.ListNotWornLately(f.ctx, service.NotWornLatelyInput{Cutoff: day.AddDate(1, 0, 0), Day: day})
		}, want: []uuid.UUID{f.work}},
		{name: "day suggestions skip unsaved outfits", list: func() ([]service.Outfit, error) {
			suggestions, err := f.outfits.SuggestSavedForDay(f.ctx, service.SuggestForDayInput{Day: day, Limit: 10})
			outfits := make([]service.Outfit, len(suggestions))
			for i, s := range suggestions {
				outfits[i] = s.Outfit
			}
			return outfits, err
		}, want: []uuid.UUID{f.work}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.list()

			require.NoError(t, err)
			ids := make([]uuid.UUID, len(got))
			for i, o := range got {
				ids[i] = o.ID
				assert.Equal(t, o.ID == f.unsaved, o.Unsaved, o.Name)
			}
			assert.ElementsMatch(t, tt.want, ids)
		})
	}

	t.Run("the worn shelf lists each unsaved outfit with its days", func(t *testing.T) {
		got, err := f.outfits.ListWornOutfits(f.ctx)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, f.unsaved, got[0].Outfit.ID)
		assert.Equal(t, []service.OutfitDayRef{{Day: f.day, Status: service.OutfitDayWorn}}, got[0].Days)
	})

	t.Run("building the same pieces makes a saved outfit instead of reusing the unsaved one", func(t *testing.T) {
		_, err := f.outfits.FindOutfitWithItems(f.ctx, service.FindOutfitWithItemsInput{UserID: f.user, ItemIDs: []uuid.UUID{f.tee, f.chinos}})

		require.ErrorIs(t, err, service.ErrNotFound)
	})
}

func TestIntegrationSaveOutfit(t *testing.T) {
	t.Parallel()

	f := setupUnsavedOutfit(t)

	saved, err := f.outfits.SaveOutfit(f.ctx, service.SaveOutfitInput{ID: f.unsaved, Name: "  Chinos Friday "})

	require.NoError(t, err)
	assert.Equal(t, f.unsaved, saved.ID, "the same row, so its days stay linked")
	assert.Equal(t, "Chinos Friday", saved.Name)
	assert.False(t, saved.Unsaved)
	listed, err := f.outfits.FilterOutfits(f.ctx, service.OutfitFilter{})
	require.NoError(t, err)
	assert.ElementsMatch(t, []uuid.UUID{f.work, f.unsaved}, outfitIDs(listed))
	days, err := f.env.wear.ListOutfitDays(f.ctx, f.day, f.day)
	require.NoError(t, err)
	require.Len(t, days, 1)
	assert.Equal(t, f.unsaved, days[0].OutfitID)
	assert.False(t, days[0].OutfitUnsaved)

	require.NoError(t, f.env.wear.ClearOutfitDay(f.ctx, f.day))

	_, err = f.outfits.GetOutfit(f.ctx, f.unsaved)
	require.NoError(t, err, "a saved outfit outlives its days")

	_, err = f.outfits.SaveOutfit(f.ctx, service.SaveOutfitInput{ID: uuid.Must(uuid.NewV7()), Name: "Missing"})
	require.ErrorIs(t, err, service.ErrOutfitNotFound)
}

func TestIntegrationRemoveFromSaved(t *testing.T) {
	t.Parallel()

	f := setupUnsavedOutfit(t)
	queries := db.New(f.env.pool)
	never := createOutfitWith(t, f.ctx, queries, f.user, "Never worn", f.chinos)
	earlier := f.day.AddDate(0, 0, -3)
	_, err := f.env.wear.SetOutfitDay(f.ctx, worn(earlier, f.work))
	require.NoError(t, err)

	err = f.outfits.DeleteOutfit(f.ctx, f.work)
	require.ErrorIs(t, err, service.ErrOutfitWorn, "a worn outfit can't be deleted")

	removed, err := f.outfits.RemoveFromSaved(f.ctx, f.work)

	require.NoError(t, err)
	assert.True(t, removed.Unsaved)
	worn, err := f.outfits.ListWornOutfits(f.ctx)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{f.unsaved, f.work}, []uuid.UUID{worn[0].Outfit.ID, worn[1].Outfit.ID}, "newest worn first")
	days, err := f.env.wear.ListOutfitDays(f.ctx, earlier, earlier)
	require.NoError(t, err)
	require.Len(t, days, 1, "its days stay")
	assertNamedWears(t, f.env, f.ctx, map[string]service.Item{"jeans": {ID: f.jeans}}, map[string]int{"jeans": 1})

	_, err = f.outfits.RemoveFromSaved(f.ctx, never.ID)
	require.ErrorIs(t, err, service.ErrOutfitNeverWorn)
	_, err = f.outfits.RemoveFromSaved(f.ctx, uuid.Must(uuid.NewV7()))
	require.ErrorIs(t, err, service.ErrOutfitNotFound)
	require.NoError(t, f.outfits.DeleteOutfit(f.ctx, never.ID), "an outfit with no worn days is deleted for good")

	require.NoError(t, f.env.wear.ClearOutfitDay(f.ctx, earlier))

	_, err = f.outfits.GetOutfit(f.ctx, f.work)
	require.ErrorIs(t, err, service.ErrOutfitNotFound, "an unsaved outfit goes when its last day is cleared")
}

type unsavedOutfitFixture struct {
	env                wearStoreEnv
	outfits            *service.OutfitService
	ctx                context.Context
	user               uuid.UUID
	tee, jeans, chinos uuid.UUID
	work, unsaved      uuid.UUID
	day                time.Time
}

func setupUnsavedOutfit(t *testing.T) unsavedOutfitFixture {
	t.Helper()

	env := setupWearStore(t)
	user := createUser(t, env.pool)
	ctx := authContext(t.Context(), user)
	queries := db.New(env.pool)
	f := unsavedOutfitFixture{
		env: env, outfits: service.NewOutfitService(nil, queries, env.items, nil, nil, nil, nil), ctx: ctx, user: user,
		tee: createItem(t, ctx, env.items, user).ID, jeans: createItem(t, ctx, env.items, user).ID, chinos: createItem(t, ctx, env.items, user).ID,
		day: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
	}
	f.work = createOutfitWith(t, ctx, queries, user, "Work", f.tee, f.jeans).ID
	entry, err := env.wear.SetOutfitDay(ctx, worn(f.day, f.work))
	require.NoError(t, err)
	swapped, err := env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: f.day, ID: entry.ID}, f.tee, f.chinos))
	require.NoError(t, err)
	f.unsaved = swapped.OutfitID
	return f
}
