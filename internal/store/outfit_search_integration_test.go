package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitService_SearchOutfits(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	outfits := newOutfitService(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)

	gig := createSearchOutfit(t, ctx, queries, db.CreateOutfitParams{UserID: userID, Name: "Gig Night", Tags: []string{"date night"}, ItemIds: []uuid.UUID{shirt.ID}})
	office := createSearchOutfit(t, ctx, queries, db.CreateOutfitParams{UserID: userID, Name: "Office Tuesday", Description: new("Navy suit and boots"), Tags: []string{}, ItemIds: []uuid.UUID{shirt.ID}})
	createSearchOutfit(t, ctx, queries, db.CreateOutfitParams{UserID: userID, Name: "Gig Draft", Tags: []string{}, ItemIds: []uuid.UUID{shirt.ID}, IsDraft: true})

	tests := []struct {
		name  string
		query string
		want  []uuid.UUID
	}{
		{name: "name prefix", query: "gig", want: []uuid.UUID{gig.ID}},
		{name: "name word", query: "night", want: []uuid.UUID{gig.ID}},
		{name: "tag", query: "date", want: []uuid.UUID{gig.ID}},
		{name: "description", query: "navy", want: []uuid.UUID{office.ID}},
		{name: "case insensitive", query: "OFFICE", want: []uuid.UUID{office.ID}},
		{name: "typo", query: "offce tuesday", want: []uuid.UUID{office.ID}},
		{name: "all terms must match", query: "gig navy", want: []uuid.UUID{}},
		{name: "no match", query: "zzz", want: []uuid.UUID{}},
		{name: "punctuation only", query: "!!", want: []uuid.UUID{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := outfits.SearchOutfits(ctx, tt.query, 8)
			require.NoError(t, err)
			assert.Equal(t, tt.want, outfitIDs(got))
		})
	}

	t.Run("populates items", func(t *testing.T) {
		got, err := outfits.SearchOutfits(ctx, "gig", 8)
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Len(t, got[0].Items, 1)
		assert.Equal(t, shirt.ID, got[0].Items[0].ID)
		assert.Equal(t, []string{"date night"}, got[0].Tags)
	})

	t.Run("other users outfits are hidden", func(t *testing.T) {
		otherCtx := authContext(t.Context(), createUser(t, env.pool))
		got, err := outfits.SearchOutfits(otherCtx, "gig", 8)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func TestIntegrationSearchOutfitsExcludesArchived(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	outfits := newOutfitService(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	activeItem := createItem(t, ctx, env.items, userID)
	archivedItem := createItem(t, ctx, env.items, userID)

	active := createSearchOutfit(t, ctx, queries, db.CreateOutfitParams{UserID: userID, Name: "Weekend Fit", Tags: []string{}, ItemIds: []uuid.UUID{activeItem.ID}})
	createSearchOutfit(t, ctx, queries, db.CreateOutfitParams{UserID: userID, Name: "Weekend Fit", Tags: []string{}, ItemIds: []uuid.UUID{archivedItem.ID}})

	_, err := env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: archivedItem.ID, Archived: true})
	require.NoError(t, err)

	got, err := outfits.SearchOutfits(ctx, "weekend", 8)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{active.ID}, outfitIDs(got))
}

func createSearchOutfit(t *testing.T, ctx context.Context, queries *db.Queries, params db.CreateOutfitParams) db.CreateOutfitRow {
	t.Helper()

	if params.Seasons == nil {
		params.Seasons = []string{}
	}
	outfit, err := queries.CreateOutfit(ctx, params)
	require.NoError(t, err)
	return outfit
}
