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

func TestIntegrationOutfitStore_WearStats(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", shirt.ID)
	never := createOutfitWith(t, ctx, outfits, userID, "Never", shirt.ID)

	first := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	last := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ctx, worn(first, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(last, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: last.AddDate(0, 0, 5), OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(first.AddDate(0, 0, 1), gym.ID))
	require.NoError(t, err)

	tests := []struct {
		name      string
		outfitID  uuid.UUID
		wantCount int
		wantLast  time.Time
	}{
		{name: "planned days do not count", outfitID: work.ID, wantCount: 2, wantLast: last},
		{name: "one wear", outfitID: gym.ID, wantCount: 1, wantLast: first.AddDate(0, 0, 1)},
		{name: "never worn", outfitID: never.ID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			count, lastWorn, err := outfits.GetOutfitWearStats(ctx, tt.outfitID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantCount, count)
			assert.True(t, tt.wantLast.Equal(lastWorn), "last worn %s, want %s", lastWorn, tt.wantLast)
		})
	}
}

func TestIntegrationOutfitStore_Occasion(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := store.NewOutfitStore(db.New(env.pool))
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)

	office, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Office", Occasion: "Business Casual"})
	require.NoError(t, err)
	assert.Equal(t, "Business Casual", office.Occasion)
	gym, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Gym", Occasion: "Athletic"})
	require.NoError(t, err)
	plain, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Plain"})
	require.NoError(t, err)
	assert.Empty(t, plain.Occasion)

	_, err = outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Bad", Occasion: "Pyjama Party"})
	require.Error(t, err, "occasion outside the list violates the CHECK constraint")

	tests := []struct {
		name     string
		occasion string
		want     []uuid.UUID
	}{
		{name: "no occasion lists all", occasion: "", want: []uuid.UUID{office.ID, gym.ID, plain.ID}},
		{name: "filters by occasion", occasion: "Athletic", want: []uuid.UUID{gym.ID}},
		{name: "occasion with no outfits", occasion: "Travel", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := outfits.ListOutfits(ctx, tt.occasion)
			require.NoError(t, err)
			assert.ElementsMatch(t, tt.want, outfitIDs(got))
		})
	}

	updated, err := outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: office.ID, Name: "Office", ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Empty(t, updated.Occasion, "saving without an occasion clears it")

	updated, err = outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: plain.ID, Name: "Plain", Occasion: "Weekend", ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Equal(t, "Weekend", updated.Occasion)
	got, err := outfits.GetOutfit(ctx, plain.ID)
	require.NoError(t, err)
	assert.Equal(t, "Weekend", got.Occasion)
}

func outfitIDs(outfits []service.Outfit) []uuid.UUID {
	ids := make([]uuid.UUID, len(outfits))
	for i, o := range outfits {
		ids[i] = o.ID
	}
	return ids
}
