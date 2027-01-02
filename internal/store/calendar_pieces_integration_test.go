//go:build integration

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

func TestIntegrationWearStore_AddCalendarPieces(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee, lazies, hoodie := createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, db.New(env.pool), userID, "Work", hoodie.ID)
	sleep, err := store.NewOccasionStore(env.pool).EnsureOccasion(ctx, "Sleep")
	require.NoError(t, err)
	night := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	next := night.AddDate(0, 0, 1)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: night, OutfitID: work.ID, Status: service.OutfitDayWorn, Append: true})
	require.NoError(t, err)

	first, err := env.wear.AddCalendarPieces(ctx, service.AddCalendarPiecesInput{
		Owner: userID, Day: night, Status: service.OutfitDayWorn, ItemIDs: []uuid.UUID{lazies.ID, tee.ID},
		Name: "Tee + Lazies", Tags: []string{"sleep"}, OccasionIDs: []uuid.UUID{sleep.ID},
	})
	require.NoError(t, err)
	assert.False(t, first.Main, "the day's main outfit stays main")
	assert.Equal(t, service.OutfitDayWorn, first.Status)

	days, err := env.wear.ListOutfitDays(ctx, night, night)
	require.NoError(t, err)
	require.Len(t, days, 2)
	added := days[1]
	assert.Equal(t, first.ID, added.ID)
	assert.True(t, added.OutfitUnsaved)
	assert.Equal(t, []string{"sleep"}, added.OutfitTags)
	require.Len(t, added.Occasions, 1)
	assert.Equal(t, sleep.ID, added.Occasions[0].ID)
	assert.True(t, added.Indoors())
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, lazies.ID: 1})

	again, err := env.wear.AddCalendarPieces(ctx, service.AddCalendarPiecesInput{
		Owner: userID, Day: next, Status: service.OutfitDayPlanned, ItemIDs: []uuid.UUID{tee.ID, lazies.ID}, Name: "Tee + Lazies",
	})
	require.NoError(t, err)
	assert.Equal(t, first.OutfitID, again.OutfitID, "the same pieces reuse the unsaved outfit")
	assert.True(t, again.Main, "an empty day's first outfit is main")
	assert.Equal(t, service.OutfitDayPlanned, again.Status)

	other := createUser(t, env.pool)
	stranger := createItem(t, authContext(t.Context(), other), env.items, other)
	_, err = env.wear.AddCalendarPieces(ctx, service.AddCalendarPiecesInput{
		Owner: userID, Day: next, Status: service.OutfitDayPlanned, ItemIDs: []uuid.UUID{tee.ID, stranger.ID}, Name: "Mixed",
	})
	require.ErrorIs(t, err, service.ErrNotFound, "someone else's piece can't be added")
}
