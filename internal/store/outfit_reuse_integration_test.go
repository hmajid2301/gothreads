package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitReuse(t *testing.T) {
	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	stranger := createUser(t, env.pool)
	ctx := authContext(t.Context(), owner)
	queries := db.New(env.pool)
	outfits := service.NewOutfitService(nil, queries, env.items, nil, nil, nil, nil)
	tee := createItem(t, ctx, env.items, owner).ID
	jeans := createItem(t, ctx, env.items, owner).ID
	coat := createItem(t, ctx, env.items, owner).ID
	draftPiece := createItem(t, ctx, env.items, owner).ID
	archivedPiece := createItem(t, ctx, env.items, owner).ID
	foreignPiece := createItem(t, authContext(t.Context(), stranger), env.items, stranger).ID

	old, err := outfits.CreateOutfit(ctx, owner, service.CreateOutfitInput{Name: "Original", Tags: []string{"work"}, ItemIDs: []uuid.UUID{tee, jeans}})
	require.NoError(t, err)
	// Seed another saved match irrespective of the service's duplicate policy.
	newer, err := queries.CreateOutfit(ctx, db.CreateOutfitParams{UserID: owner, Name: "Newer", ItemIds: []uuid.UUID{tee, jeans}, Seasons: []string{}})
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), `UPDATE outfits SET created_at = '2025-01-01' WHERE id = $1`, old.ID)
	require.NoError(t, err)
	_, err = outfits.CreateDraft(ctx, owner, service.CreateOutfitInput{ItemIDs: []uuid.UUID{draftPiece}})
	require.NoError(t, err)
	_, err = outfits.CreateOutfit(ctx, owner, service.CreateOutfitInput{Name: "Soon archived", ItemIDs: []uuid.UUID{archivedPiece}})
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), `UPDATE items SET archived_at = now(), left_on = current_date WHERE id = $1`, archivedPiece)
	require.NoError(t, err)
	_, err = outfits.CreateOutfit(authContext(t.Context(), stranger), stranger, service.CreateOutfitInput{Name: "Private", ItemIDs: []uuid.UUID{foreignPiece}})
	require.NoError(t, err)

	t.Run("newest breaks ties without wear history", func(t *testing.T) {
		got, err := outfits.CreateOutfit(ctx, owner, service.CreateOutfitInput{Name: "Another name", ItemIDs: []uuid.UUID{jeans, tee}})

		require.NoError(t, err)
		assert.Equal(t, newer.ID, got.ID)
	})

	day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	_, err = env.wear.SetOutfitDay(ctx, worn(day, old.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day.AddDate(0, 0, 1), OutfitID: newer.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)

	for _, tt := range []struct {
		name string
		ids  []uuid.UUID
		want uuid.UUID
	}{
		{name: "most recently worn beats newest and ignores order", ids: []uuid.UUID{jeans, tee}, want: old.ID},
		{name: "item membership is a set", ids: []uuid.UUID{jeans, tee, tee}, want: old.ID},
		{name: "saved superset does not match", ids: []uuid.UUID{tee}},
		{name: "saved subset does not match", ids: []uuid.UUID{tee, jeans, coat}},
		{name: "draft does not match", ids: []uuid.UUID{draftPiece}},
		{name: "archived does not match", ids: []uuid.UUID{archivedPiece}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := outfits.CreateOutfit(ctx, owner, service.CreateOutfitInput{Name: "Separate name", ItemIDs: tt.ids})

			require.NoError(t, err)
			if tt.want == uuid.Nil {
				assert.Equal(t, "Separate name", got.Name)
				assert.False(t, got.IsDraft)
				assert.False(t, got.Reused)
				return
			}
			assert.Equal(t, tt.want, got.ID)
			assert.Equal(t, "Original", got.Name)
			assert.Equal(t, []string{"work"}, got.Tags)
			assert.True(t, got.Reused)
		})
	}

	t.Run("lookup is scoped to the owner even without row-level filtering", func(t *testing.T) {
		_, err := db.New(env.owner).FindOutfitWithItems(t.Context(), db.FindOutfitWithItemsParams{
			UserID: owner, ItemIds: []uuid.UUID{foreignPiece},
		})

		require.ErrorIs(t, err, pgx.ErrNoRows)
	})
	t.Run("edit notice excludes the outfit being edited", func(t *testing.T) {
		got, err := outfits.FindOutfitWithItems(ctx, service.FindOutfitWithItemsInput{
			UserID: owner, ExcludeID: old.ID, ItemIDs: []uuid.UUID{tee, jeans},
		})

		require.NoError(t, err)
		assert.Equal(t, newer.ID, got.ID)
	})
	t.Run("explicit copy preserves its own name and tags", func(t *testing.T) {
		got, err := outfits.CreateOutfit(ctx, owner, service.CreateOutfitInput{
			Name: "Another name", Tags: []string{"travel"}, ItemIDs: []uuid.UUID{tee, jeans}, AllowDuplicate: true,
		})

		require.NoError(t, err)
		assert.NotEqual(t, old.ID, got.ID)
		assert.False(t, got.Reused)
		assert.Equal(t, "Another name", got.Name)
		assert.Equal(t, []string{"travel"}, got.Tags)
	})
}
