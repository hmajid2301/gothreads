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

func TestIntegrationEnsureOccasion(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	occasions := service.NewOccasionService(store.NewOccasionStore(pool))
	ctx := authContext(t.Context(), createUser(t, pool))

	work, err := occasions.Ensure(ctx, "Work")
	require.NoError(t, err)

	for _, name := range []string{"work", " WORK ", "Work"} {
		got, err := occasions.Ensure(ctx, name)
		require.NoError(t, err)
		assert.Equal(t, work, got, name)
	}

	_, err = occasions.Archive(ctx, work.ID)
	require.NoError(t, err)
	active, err := occasions.Active(ctx)
	require.NoError(t, err)
	assert.Empty(t, active)

	restored, err := occasions.Ensure(ctx, "work")
	require.NoError(t, err)
	assert.Equal(t, service.Occasion{ID: work.ID, Name: "Work"}, restored)

	all, err := occasions.List(ctx)
	require.NoError(t, err)
	assert.Equal(t, []service.Occasion{restored}, all)
}

func TestIntegrationRenameOccasionConflict(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	occasions := service.NewOccasionService(store.NewOccasionStore(pool))
	ctx := authContext(t.Context(), createUser(t, pool))
	otherCtx := authContext(t.Context(), createUser(t, pool))

	work, err := occasions.Ensure(ctx, "Work")
	require.NoError(t, err)
	date, err := occasions.Ensure(ctx, "Date")
	require.NoError(t, err)

	_, err = occasions.Rename(ctx, date.ID, "work")
	require.ErrorIs(t, err, service.ErrOccasionExists)

	renamed, err := occasions.Rename(ctx, work.ID, "Office")
	require.NoError(t, err)
	assert.Equal(t, "Office", renamed.Name)

	_, err = occasions.Rename(otherCtx, work.ID, "Mine")
	require.ErrorIs(t, err, service.ErrOccasionNotFound)
	_, err = occasions.Archive(otherCtx, work.ID)
	require.ErrorIs(t, err, service.ErrOccasionNotFound)
	other, err := occasions.List(otherCtx)
	require.NoError(t, err)
	assert.Empty(t, other)

	sameName, err := occasions.Ensure(otherCtx, "Office")
	require.NoError(t, err)
	assert.NotEqual(t, work.ID, sameName.ID)
}

func TestIntegrationArchiveKeepsHistory(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	occasions := service.NewOccasionService(store.NewOccasionStore(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	outfit := createOutfitWith(t, ctx, db.New(env.pool), userID, "Work fit", shirt.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	planned := day.AddDate(0, 0, 1)

	_, err := env.wear.SetOutfitDay(ctx, worn(day, outfit.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: planned, OutfitID: outfit.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)

	work, err := occasions.Ensure(ctx, "Work")
	require.NoError(t, err)
	linkOccasions(t, env, ctx, day, work.ID)
	linkOccasions(t, env, ctx, planned, work.ID)

	_, err = occasions.Archive(ctx, work.ID)
	require.NoError(t, err)

	earlier := day.AddDate(0, 0, -40)
	_, err = env.wear.SetOutfitDay(ctx, worn(earlier, outfit.ID))
	require.NoError(t, err)
	linkOccasions(t, env, ctx, earlier, work.ID)

	tests := []struct {
		name string
		from time.Time
		want int
	}{
		{name: "range excludes older days", from: day.AddDate(0, 0, -30), want: 1},
		{name: "zero time counts all days", from: time.Time{}, want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			counts, err := occasions.WearCounts(ctx, tt.from)
			require.NoError(t, err)
			assert.Equal(t, []service.OccasionCount{{Occasion: service.Occasion{ID: work.ID, Name: "Work", Archived: true}, Count: tt.want}}, counts)
		})
	}
}

func TestIntegrationDayOccasionsLifecycle(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	occasions := service.NewOccasionService(store.NewOccasionStore(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	otherCtx := authContext(t.Context(), createUser(t, env.pool))

	shirt := createItem(t, ctx, env.items, userID)
	outfits := db.New(env.pool)
	work := createOutfitWith(t, ctx, outfits, userID, "Work fit", shirt.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym fit", shirt.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	office, err := occasions.Ensure(ctx, "Work")
	require.NoError(t, err)
	dinner, err := occasions.Ensure(ctx, "Date")
	require.NoError(t, err)

	err = env.wear.SetOutfitDayOccasions(ctx, day, []uuid.UUID{office.ID})
	require.ErrorIs(t, err, service.ErrNotFound)

	_, err = env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	linkOccasions(t, env, ctx, day, office.ID, dinner.ID)
	assert.Equal(t, []service.Occasion{dinner, office}, dayOccasions(t, env, ctx, day))

	_, err = env.wear.SetOutfitDay(ctx, worn(day, gym.ID))
	require.NoError(t, err)
	assert.Equal(t, []service.Occasion{dinner, office}, dayOccasions(t, env, ctx, day))

	err = env.wear.SetOutfitDayOccasions(otherCtx, day, []uuid.UUID{office.ID})
	require.ErrorIs(t, err, service.ErrNotFound)

	linkOccasions(t, env, ctx, day)
	assert.Empty(t, dayOccasions(t, env, ctx, day))

	linkOccasions(t, env, ctx, day, office.ID)
	require.NoError(t, env.wear.ClearOutfitDay(ctx, day))
	_, err = env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	assert.Empty(t, dayOccasions(t, env, ctx, day))
}

func linkOccasions(t *testing.T, env wearStoreEnv, ctx context.Context, day time.Time, ids ...uuid.UUID) {
	t.Helper()

	require.NoError(t, env.wear.SetOutfitDayOccasions(ctx, day, ids))
}

func dayOccasions(t *testing.T, env wearStoreEnv, ctx context.Context, day time.Time) []service.Occasion {
	t.Helper()

	days, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	require.Len(t, days, 1)
	return days[0].Occasions
}
