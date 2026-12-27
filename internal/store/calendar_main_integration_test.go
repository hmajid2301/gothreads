package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_MainEntry(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	q := db.New(env.pool)
	a := createOutfitWith(t, ctx, q, userID, "Commute", item.ID)
	b := createOutfitWith(t, ctx, q, userID, "Gym", item.ID)
	c := createOutfitWith(t, ctx, q, userID, "Dinner", item.ID)
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	add := func(outfitID uuid.UUID) service.OutfitDay {
		t.Helper()
		od, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn, Append: true})
		require.NoError(t, err)
		return od
	}
	order := func() []uuid.UUID {
		t.Helper()
		entries, err := env.wear.ListOutfitDays(ctx, day, day)
		require.NoError(t, err)
		ids := make([]uuid.UUID, len(entries))
		for i, e := range entries {
			ids[i] = e.OutfitID
		}
		return ids
	}

	ea, eb := add(a.ID), add(b.ID)
	add(c.ID)
	assert.True(t, ea.Main, "an outfit on an empty day becomes main")
	assert.False(t, eb.Main, "a later outfit does not become main")
	again := add(b.ID)
	assert.False(t, again.Main)
	assert.Equal(t, []uuid.UUID{a.ID, b.ID, c.ID}, order(), "the earliest entry leads by default")

	require.NoError(t, env.wear.SetCalendarEntryMain(ctx, service.EntryRef{Day: day, ID: eb.ID}))
	assert.Equal(t, []uuid.UUID{b.ID, a.ID, c.ID}, order(), "the chosen entry leads")

	require.NoError(t, env.wear.SetCalendarEntryMain(ctx, service.EntryRef{Day: day, ID: ea.ID}))
	assert.Equal(t, []uuid.UUID{a.ID, b.ID, c.ID}, order(), "choosing again moves the main flag")

	require.NoError(t, env.wear.ClearCalendarEntry(ctx, service.EntryRef{Day: day, ID: ea.ID}))
	assert.Equal(t, []uuid.UUID{b.ID, c.ID}, order(), "removing the main entry promotes the next one")

	other := authContext(t.Context(), createUser(t, env.pool))
	require.ErrorIs(t, env.wear.SetCalendarEntryMain(other, service.EntryRef{Day: day, ID: eb.ID}), service.ErrNotFound)
	require.ErrorIs(t, env.wear.SetCalendarEntryMain(ctx, service.EntryRef{Day: day.AddDate(0, 0, 1), ID: eb.ID}), service.ErrNotFound)
}

func TestIntegrationWearStore_AppendIsIdempotentPerOutfit(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	q := db.New(env.pool)
	a := createOutfitWith(t, ctx, q, userID, "Commute", shirt.ID)
	b := createOutfitWith(t, ctx, q, userID, "Weekend", jeans.ID)
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	appendAs := func(outfitID uuid.UUID, status service.OutfitDayStatus) service.OutfitDay {
		t.Helper()
		od, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: status, Append: true})
		require.NoError(t, err)
		return od
	}

	planned := appendAs(b.ID, service.OutfitDayPlanned)
	first := appendAs(a.ID, service.OutfitDayWorn)
	again := appendAs(a.ID, service.OutfitDayWorn)

	assert.Equal(t, first.ID, again.ID, "adding the same outfit twice keeps one entry")
	assert.Equal(t, "Commute", again.OutfitName)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 0})

	confirmed := appendAs(b.ID, service.OutfitDayWorn)

	assert.Equal(t, planned.ID, confirmed.ID, "wearing a planned outfit confirms its entry")
	assert.Equal(t, service.OutfitDayWorn, confirmed.Status)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})
	entries, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, b.ID, entries[0].OutfitID, "the earliest entry stays main")
}
