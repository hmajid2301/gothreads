package store_test

import (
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

func TestIntegrationShareStore_Lifecycle(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	shares := store.NewShareStore(db.New(pool))
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	outfit := createOutfitWith(t, ownerCtx, db.New(pool), ownerID, "Weekend")
	expires := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	forever, err := shares.CreateShareLink(ownerCtx, service.CreateShareLinkParams{
		UserID: ownerID, TokenHash: service.HashShareToken("a"), OutfitID: &outfit.ID,
	})
	require.NoError(t, err)
	assert.Empty(t, forever.Label)
	assert.Nil(t, forever.ExpiresAt)

	weekly, err := shares.CreateShareLink(ownerCtx, service.CreateShareLinkParams{
		UserID: ownerID, TokenHash: service.HashShareToken("b"), Label: "For Sam", ExpiresAt: &expires, OutfitID: &outfit.ID,
	})
	require.NoError(t, err)
	assert.Equal(t, "For Sam", weekly.Label)
	require.NotNil(t, weekly.ExpiresAt)
	assert.True(t, expires.Equal(*weekly.ExpiresAt))

	links, err := shares.ListShareLinks(ownerCtx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []uuid.UUID{forever.ID, weekly.ID}, []uuid.UUID{links[0].ID, links[1].ID})

	require.NoError(t, shares.DeleteShareLink(ownerCtx, forever.ID))
	links, err = shares.ListShareLinks(ownerCtx)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, weekly.ID, links[0].ID)

	require.ErrorIs(t, shares.DeleteShareLink(ownerCtx, forever.ID), service.ErrNotFound)
}

func TestIntegrationShareStore_ListCollage(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	shares := store.NewShareStore(queries)
	items := gothreadstest.NewItemService(pool)
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	shirt := createItem(t, ownerCtx, items, ownerID)
	jeans := createItem(t, ownerCtx, items, ownerID)
	full := createOutfitWith(t, ownerCtx, queries, ownerID, "Weekend", jeans.ID, shirt.ID)
	empty := createOutfitWith(t, ownerCtx, queries, ownerID, "Bare")

	created, err := shares.CreateShareLink(ownerCtx, service.CreateShareLinkParams{
		UserID: ownerID, TokenHash: service.HashShareToken("full"), OutfitID: &full.ID,
	})
	require.NoError(t, err)
	require.Len(t, created.Collage, 2)
	assert.Equal(t, jeans.ID, created.Collage[0].ID)

	_, err = shares.CreateShareLink(ownerCtx, service.CreateShareLinkParams{
		UserID: ownerID, TokenHash: service.HashShareToken("empty"), OutfitID: &empty.ID,
	})
	require.NoError(t, err)

	links, err := shares.ListShareLinks(ownerCtx)
	require.NoError(t, err)
	collages := map[string][]uuid.UUID{}
	for _, l := range links {
		for _, item := range l.Collage {
			collages[l.OutfitName] = append(collages[l.OutfitName], item.ID)
		}
	}
	assert.Equal(t, map[string][]uuid.UUID{"Weekend": {jeans.ID, shirt.ID}}, collages)
}

func TestIntegrationShareStore_OwnerIsolation(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	shares := store.NewShareStore(db.New(pool))
	ownerID := createUser(t, pool)
	outfit := createOutfitWith(t, authContext(t.Context(), ownerID), db.New(pool), ownerID, "Weekend")
	link, err := shares.CreateShareLink(authContext(t.Context(), ownerID), service.CreateShareLinkParams{
		UserID: ownerID, TokenHash: service.HashShareToken("a"), OutfitID: &outfit.ID,
	})
	require.NoError(t, err)

	strangerID := createUser(t, pool)
	strangerCtx := authContext(t.Context(), strangerID)

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{name: "list hides other users' links", run: func(t *testing.T) {
			links, err := shares.ListShareLinks(strangerCtx)
			require.NoError(t, err)
			assert.Empty(t, links)
		}},
		{name: "delete of other users' link is not found", run: func(t *testing.T) {
			require.ErrorIs(t, shares.DeleteShareLink(strangerCtx, link.ID), service.ErrNotFound)
		}},
		{name: "create for another user is rejected", run: func(t *testing.T) {
			_, err := shares.CreateShareLink(strangerCtx, service.CreateShareLinkParams{
				UserID: ownerID, TokenHash: service.HashShareToken("b"), OutfitID: &outfit.ID,
			})
			require.Error(t, err)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegrationShareStore_ShowSizes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		showSizes bool
	}{
		{name: "off by default", showSizes: false},
		{name: "on when chosen", showSizes: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			shares := store.NewShareStore(db.New(pool))
			ownerID := createUser(t, pool)
			ownerCtx := authContext(t.Context(), ownerID)
			outfit := createOutfitWith(t, ownerCtx, db.New(pool), ownerID, "Weekend")

			link, err := shares.CreateShareLink(ownerCtx, service.CreateShareLinkParams{
				UserID: ownerID, TokenHash: service.HashShareToken("sz"), OutfitID: &outfit.ID, ShowSizes: tt.showSizes,
			})
			require.NoError(t, err)
			assert.Equal(t, tt.showSizes, link.ShowSizes)

			owner, err := shares.GetShareOwner(shareContext(t.Context(), "sz"))
			require.NoError(t, err)
			assert.Equal(t, tt.showSizes, owner.ShowSizes)
		})
	}
}

func TestIntegrationMigration_ShareShowSizes(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	ownerID := createUser(t, pool)
	outfit := createOutfitWith(t, authContext(t.Context(), ownerID), db.New(pool), ownerID, "Weekend")

	owner := gothreadstest.OwnerPool(t, pool)
	gothreadstest.MigrateDownTo(t, pool, 20261216000004)
	_, err := owner.Exec(t.Context(), `INSERT INTO share_links (user_id, token_hash, outfit_id) VALUES ($1, $2, $3)`, ownerID, service.HashShareToken("old"), outfit.ID)
	require.NoError(t, err)

	gothreadstest.MigrateUpTo(t, pool, 20261216000005)
	var showSizes bool
	require.NoError(t, owner.QueryRow(t.Context(), `SELECT show_sizes FROM share_links WHERE user_id = $1`, ownerID).Scan(&showSizes))
	assert.False(t, showSizes)
}
