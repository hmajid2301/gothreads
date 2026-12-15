package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationShareRLS_OutfitScopedLink(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	other := createItem(t, env.ownerCtx, env.items, env.ownerID)
	otherOutfit, err := env.outfits.CreateOutfit(env.ownerCtx, env.ownerID, service.CreateOutfitInput{Name: "Office", ItemIDs: []uuid.UUID{other.ID}})
	require.NoError(t, err)

	_, err = env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{
		UserID: env.ownerID, TokenHash: service.HashShareToken("one"), OutfitID: &env.outfit.ID,
	})
	require.NoError(t, err)

	ctx := shareContext(t.Context(), "one")
	owner, err := env.shares.GetShareOwner(ctx)
	require.NoError(t, err)
	require.NotNil(t, owner.OutfitID)
	assert.Equal(t, env.outfit.ID, *owner.OutfitID)
	assert.False(t, owner.PasswordProtected())

	outfits, err := env.outfits.ListOutfits(ctx)
	require.NoError(t, err)
	require.Len(t, outfits, 1)
	assert.Equal(t, env.outfit.ID, outfits[0].ID)

	_, err = env.outfits.GetOutfit(ctx, otherOutfit.ID)
	require.ErrorIs(t, err, service.ErrOutfitNotFound)

	items, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1, "only items in the shared outfit")
	assert.Equal(t, env.item.ID, items[0].ID)

	_, err = env.items.GetItem(ctx, other.ID)
	require.ErrorIs(t, err, service.ErrItemNotFound)

	outfit, err := env.outfits.GetOutfit(ctx, env.outfit.ID)
	require.NoError(t, err)
	require.Len(t, outfit.Items, 1)
	assert.Equal(t, env.item.ID, outfit.Items[0].ID)
}

func TestIntegrationShareStore_ScopeAndPassword(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)

	link, err := env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{
		UserID: env.ownerID, TokenHash: service.HashShareToken("locked"), OutfitID: &env.outfit.ID, PasswordHash: []byte("bcrypt-hash"),
	})
	require.NoError(t, err)
	assert.True(t, link.HasPassword)
	require.NotNil(t, link.OutfitID)
	assert.Equal(t, "Weekend", link.OutfitName, "create returns the outfit name for the new row")

	links, err := env.shares.ListShareLinks(env.ownerCtx)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, "Weekend", links[0].OutfitName)
	assert.True(t, links[0].HasPassword)

	owner, err := env.shares.GetShareOwner(shareContext(t.Context(), "locked"))
	require.NoError(t, err)
	assert.Equal(t, []byte("bcrypt-hash"), owner.PasswordHash)

	strangerID := createUser(t, env.pool)
	_, err = env.shares.CreateShareLink(authContext(t.Context(), strangerID), service.CreateShareLinkParams{
		UserID: strangerID, TokenHash: service.HashShareToken("steal"), OutfitID: &env.outfit.ID,
	})
	require.ErrorIs(t, err, service.ErrNotFound, "cannot share someone else's outfit")

	missing := uuid.Must(uuid.NewV7())
	_, err = env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{
		UserID: env.ownerID, TokenHash: service.HashShareToken("missing"), OutfitID: &missing,
	})
	require.ErrorIs(t, err, service.ErrNotFound)

	draft, err := env.outfits.CreateDraft(env.ownerCtx, env.ownerID, service.CreateOutfitInput{})
	require.NoError(t, err)
	_, err = env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{
		UserID: env.ownerID, TokenHash: service.HashShareToken("draft"), OutfitID: &draft.ID,
	})
	require.ErrorIs(t, err, service.ErrNotFound, "drafts cannot be shared")

	_, err = env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{
		UserID: env.ownerID, TokenHash: service.HashShareToken("wardrobe"),
	})
	require.ErrorIs(t, err, service.ErrNotFound, "wardrobe-wide links are gone")

	require.NoError(t, env.outfits.DeleteOutfit(env.ownerCtx, env.outfit.ID))
	links, err = env.shares.ListShareLinks(env.ownerCtx)
	require.NoError(t, err)
	assert.Empty(t, links, "deleting the outfit removes its links")
}
