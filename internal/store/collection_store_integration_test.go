package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationCollectionStoreCRUD(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	target := 10

	created, err := env.collections.CreateCollection(env.ctx, service.CollectionWrite{
		UserID: env.owner, Name: "Autumn capsule", Description: "Cosy", Season: "autumn", Target: &target,
		ItemIDs: []uuid.UUID{env.top.ID, env.shoes.ID},
	})
	require.NoError(t, err)
	assert.Equal(t, "Autumn capsule", created.Name)
	assert.Equal(t, "autumn", created.Season)
	require.NotNil(t, created.Target)
	assert.Equal(t, 10, *created.Target)

	_, err = env.collections.CreateCollection(env.ctx, service.CollectionWrite{UserID: env.owner, Name: "AUTUMN CAPSULE"})
	require.ErrorIs(t, err, service.ErrCollectionNameTaken)

	other, err := env.collections.CreateCollection(env.ctx, service.CollectionWrite{UserID: env.owner, Name: "Office week"})
	require.NoError(t, err)
	_, err = env.collections.UpdateCollection(env.ctx, service.CollectionWrite{ID: other.ID, Name: "autumn capsule"})
	require.ErrorIs(t, err, service.ErrCollectionNameTaken)

	updated, err := env.collections.UpdateCollection(env.ctx, service.CollectionWrite{ID: created.ID, Name: "Winter capsule", Season: "winter"})
	require.NoError(t, err)
	assert.Equal(t, "Winter capsule", updated.Name)
	assert.Nil(t, updated.Target)

	all, err := env.collections.ListCollections(env.ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 2)
	winter, err := env.collections.ListCollections(env.ctx, "winter")
	require.NoError(t, err)
	require.Len(t, winter, 1)
	assert.Equal(t, 2, winter[0].Active)
	require.Len(t, winter[0].Items, 2)
	assert.ElementsMatch(t, []string{"/images/top.png", "/images/shoes.png"}, []string{winter[0].Items[0].ImageURL, winter[0].Items[1].ImageURL})

	memberships, err := env.collections.ListCollectionsForItem(env.ctx, env.top.ID)
	require.NoError(t, err)
	require.Len(t, memberships, 2)
	assert.Equal(t, "Office week", memberships[0].Name)
	assert.False(t, memberships[0].Member)
	assert.True(t, memberships[1].Member)

	require.NoError(t, env.collections.DeleteCollection(env.ctx, created.ID))
	_, err = env.collections.GetCollection(env.ctx, created.ID)
	require.ErrorIs(t, err, service.ErrCollectionNotFound)
	require.ErrorIs(t, env.collections.DeleteCollection(env.ctx, created.ID), service.ErrCollectionNotFound)
	_, err = env.items.GetItem(env.ctx, env.top.ID)
	require.NoError(t, err, "deleting a collection keeps its items")
}

func TestIntegrationCollectionStoreMembers(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	c := env.createCollection(t, "Capsule")

	n, err := env.collections.AddCollectionItems(env.ctx, c.ID, []uuid.UUID{env.top.ID, env.shoes.ID})
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = env.collections.AddCollectionItems(env.ctx, c.ID, []uuid.UUID{env.top.ID, env.jeans.ID})
	require.NoError(t, err)
	assert.Equal(t, 1, n, "existing members are skipped")

	found, err := env.items.SearchItems(env.ctx, service.ItemFilter{Collection: &c.ID})
	require.NoError(t, err)
	assert.ElementsMatch(t, []uuid.UUID{env.top.ID, env.shoes.ID, env.jeans.ID}, itemIDs(found))
	found, err = env.items.SearchItems(env.ctx, service.ItemFilter{Collection: &c.ID, Query: "jeans"})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{env.jeans.ID}, itemIDs(found))

	require.NoError(t, env.collections.RemoveCollectionItem(env.ctx, c.ID, env.shoes.ID))
	require.NoError(t, env.collections.RemoveCollectionItem(env.ctx, c.ID, env.shoes.ID), "removing twice is fine")

	require.NoError(t, env.items.DeleteItem(env.ctx, env.jeans.ID))
	found, err = env.items.SearchItems(env.ctx, service.ItemFilter{Collection: &c.ID})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{env.top.ID}, itemIDs(found), "deleting an item drops its membership")

	require.NoError(t, env.collections.DeleteCollection(env.ctx, c.ID))
	var rows int
	require.NoError(t, env.pool.QueryRow(env.ctx, `SELECT count(*) FROM collection_items WHERE collection_id = $1`, c.ID).Scan(&rows))
	assert.Zero(t, rows, "deleting a collection drops its memberships")
}

func TestIntegrationCollectionStoreListItems(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	capsule := env.createCollection(t, "Capsule")
	other := env.createCollection(t, "Office")
	draft := env.newItem(t, "Draft tee", "Tops")
	old := env.newItem(t, "Old jeans", "Bottoms")
	_, err := env.collections.AddCollectionItems(env.ctx, capsule.ID, []uuid.UUID{env.top.ID, env.jeans.ID, env.shoes.ID, draft.ID, old.ID})
	require.NoError(t, err)
	_, err = env.collections.AddCollectionItems(env.ctx, other.ID, []uuid.UUID{env.bag.ID})
	require.NoError(t, err)
	_, err = env.pool.Exec(env.ctx, `UPDATE items SET wear_count = 5, color = 'indigo', color_swatch = 'Navy' WHERE id = $1`, env.jeans.ID)
	require.NoError(t, err)
	_, err = env.pool.Exec(env.ctx, `UPDATE items SET wear_count = 2 WHERE id = $1`, env.shoes.ID)
	require.NoError(t, err)
	_, err = env.pool.Exec(env.ctx, `UPDATE items SET is_draft = true WHERE id = $1`, draft.ID)
	require.NoError(t, err)
	archiveItem(t, env.pool, env.ctx, old.ID)

	got, err := env.collections.ListCollections(env.ctx, "")

	require.NoError(t, err)
	require.Len(t, got, 2)
	byName := map[string]service.Collection{got[0].Name: got[0], got[1].Name: got[1]}
	items := byName["Capsule"].Items
	require.Len(t, items, 3, "drafts and archived items are left out")
	assert.Equal(t, []uuid.UUID{env.jeans.ID, env.shoes.ID, env.top.ID}, itemIDs(items), "most worn first")
	assert.Equal(t, 5, items[0].WearCount)
	assert.Equal(t, "indigo", items[0].Color)
	assert.Equal(t, "Navy", items[0].ColorSwatch)
	assert.Equal(t, "/images/shoes.png", items[1].ImageURL)
	assert.Equal(t, []uuid.UUID{env.bag.ID}, itemIDs(byName["Office"].Items))
}

func TestIntegrationCollectionOutfits(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	c := env.createCollection(t, "Capsule")
	_, err := env.collections.AddCollectionItems(env.ctx, c.ID, []uuid.UUID{env.top.ID, env.jeans.ID, env.shoes.ID})
	require.NoError(t, err)
	outsider := env.newItem(t, "Red skirt", "Bottoms")

	inside := env.createOutfit(t, "Inside", env.top.ID, env.jeans.ID, env.bag.ID)
	env.createOutfit(t, "Uses an outsider", env.top.ID, outsider.ID)
	env.createOutfit(t, "Accessories only", env.bag.ID)
	draft := env.createOutfit(t, "Draft", env.top.ID, env.shoes.ID)
	_, err = env.pool.Exec(env.ctx, `UPDATE outfits SET is_draft = true WHERE id = $1`, draft.ID)
	require.NoError(t, err)
	archived := env.createOutfit(t, "With archived member", env.top.ID, env.shoes.ID)
	archiveItem(t, env.pool, env.ctx, env.shoes.ID)

	got, err := env.outfits.FilterOutfits(env.ctx, service.OutfitFilter{Collection: &c.ID, Sort: service.SortNewest})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{archived.ID, inside.ID}, outfitIDs(got))

	browse, err := env.outfits.BrowseOutfits(env.ctx, service.OutfitFilter{Collection: &c.ID, Sort: service.SortNewest})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{archived.ID, inside.ID}, outfitIDs(browse.Outfits))
	assert.Equal(t, map[uuid.UUID]int{c.ID: 2}, browse.Counts.Collection)

	suggested, err := env.outfits.SuggestSavedForDay(env.ctx, service.SuggestForDayInput{Day: time.Now(), Limit: 10, CollectionID: &c.ID})
	require.NoError(t, err)
	require.Len(t, suggested, 1, "archived outfits are never suggested")
	assert.Equal(t, inside.ID, suggested[0].Outfit.ID)
}

func TestIntegrationCollectionRLS(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	c := env.createCollection(t, "Mine")
	_, err := env.collections.AddCollectionItems(env.ctx, c.ID, []uuid.UUID{env.top.ID})
	require.NoError(t, err)

	stranger := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), stranger)
	strangerItem := createItem(t, strangerCtx, env.items, stranger)
	theirs, err := env.collections.CreateCollection(strangerCtx, service.CollectionWrite{UserID: stranger, Name: "Theirs"})
	require.NoError(t, err)

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{name: "list", run: func(t *testing.T) {
			got, err := env.collections.ListCollections(strangerCtx, "")
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, theirs.ID, got[0].ID)
		}},
		{name: "get", run: func(t *testing.T) {
			_, err := env.collections.GetCollection(strangerCtx, c.ID)
			require.ErrorIs(t, err, service.ErrCollectionNotFound)
		}},
		{name: "update", run: func(t *testing.T) {
			_, err := env.collections.UpdateCollection(strangerCtx, service.CollectionWrite{ID: c.ID, Name: "Hacked"})
			require.ErrorIs(t, err, service.ErrCollectionNotFound)
		}},
		{name: "delete", run: func(t *testing.T) {
			require.ErrorIs(t, env.collections.DeleteCollection(strangerCtx, c.ID), service.ErrCollectionNotFound)
		}},
		{name: "add to someone else's collection", run: func(t *testing.T) {
			n, err := env.collections.AddCollectionItems(strangerCtx, c.ID, []uuid.UUID{strangerItem.ID})
			require.NoError(t, err)
			assert.Zero(t, n)
		}},
		{name: "add someone else's item to your collection", run: func(t *testing.T) {
			n, err := env.collections.AddCollectionItems(strangerCtx, theirs.ID, []uuid.UUID{env.top.ID})
			require.NoError(t, err)
			assert.Zero(t, n)
		}},
		{name: "raw insert of someone else's item", run: func(t *testing.T) {
			_, err := env.pool.Exec(strangerCtx, `INSERT INTO collection_items (collection_id, item_id, user_id) VALUES ($1, $2, $3)`, theirs.ID, env.top.ID, stranger)
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, "42501", pgErr.Code)
		}},
		{name: "remove", run: func(t *testing.T) {
			require.NoError(t, env.collections.RemoveCollectionItem(strangerCtx, c.ID, env.top.ID))
			found, err := env.items.SearchItems(env.ctx, service.ItemFilter{Collection: &c.ID})
			require.NoError(t, err)
			assert.Len(t, found, 1, "the owner's membership survives")
		}},
		{name: "search by someone else's collection", run: func(t *testing.T) {
			found, err := env.items.SearchItems(strangerCtx, service.ItemFilter{Collection: &c.ID})
			require.NoError(t, err)
			assert.Empty(t, found)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestIntegrationShareRLS_CollectionLink(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	c := env.createCollection(t, "Capsule")
	draft := env.newItem(t, "Draft tee", "Tops")
	_, err := env.pool.Exec(env.ctx, `UPDATE items SET is_draft = true WHERE id = $1`, draft.ID)
	require.NoError(t, err)
	_, err = env.collections.AddCollectionItems(env.ctx, c.ID, []uuid.UUID{env.top.ID, env.shoes.ID, env.jeans.ID, draft.ID})
	require.NoError(t, err)
	archiveItem(t, env.pool, env.ctx, env.jeans.ID)
	outfit := env.createOutfit(t, "Capsule look", env.top.ID, env.shoes.ID)
	otherCollection := env.createCollection(t, "Other")
	_, err = env.collections.AddCollectionItems(env.ctx, otherCollection.ID, []uuid.UUID{env.bag.ID})
	require.NoError(t, err)

	past := time.Now().Add(-time.Hour)
	env.createLink(t, service.CreateShareLinkParams{Token: "collection", CollectionID: &c.ID})
	env.createLink(t, service.CreateShareLinkParams{Token: "outfit", OutfitID: &outfit.ID})
	env.createLink(t, service.CreateShareLinkParams{Token: "expired", CollectionID: &c.ID, ExpiresAt: &past})

	t.Run("collection link sees its active members and no outfits", func(t *testing.T) {
		ctx := shareContext(t.Context(), "collection")

		owner, err := env.shares.GetShareOwner(ctx)
		require.NoError(t, err)
		require.NotNil(t, owner.CollectionID)
		assert.Equal(t, c.ID, *owner.CollectionID)
		assert.Nil(t, owner.OutfitID)

		items, err := env.items.ListItems(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, []uuid.UUID{env.top.ID, env.shoes.ID}, itemIDs(items))

		got, err := env.collections.GetCollection(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, "Capsule", got.Name)
		_, err = env.collections.GetCollection(ctx, otherCollection.ID)
		require.ErrorIs(t, err, service.ErrCollectionNotFound)

		outfits, err := env.outfits.ListOutfits(ctx)
		require.NoError(t, err)
		assert.Empty(t, outfits)
		_, err = env.outfits.GetOutfit(ctx, outfit.ID)
		require.ErrorIs(t, err, service.ErrOutfitNotFound)
	})

	t.Run("outfit link sees its outfit and no collections", func(t *testing.T) {
		ctx := shareContext(t.Context(), "outfit")

		outfits, err := env.outfits.ListOutfits(ctx)
		require.NoError(t, err)
		assert.Equal(t, []uuid.UUID{outfit.ID}, outfitIDs(outfits))
		items, err := env.items.ListItems(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, []uuid.UUID{env.top.ID, env.shoes.ID}, itemIDs(items))

		collections, err := env.collections.ListCollections(ctx, "")
		require.NoError(t, err)
		assert.Empty(t, collections)
	})

	t.Run("expired link sees nothing", func(t *testing.T) {
		ctx := shareContext(t.Context(), "expired")

		items, err := env.items.ListItems(ctx)
		require.NoError(t, err)
		assert.Empty(t, items)
		collections, err := env.collections.ListCollections(ctx, "")
		require.NoError(t, err)
		assert.Empty(t, collections)
		outfits, err := env.outfits.ListOutfits(ctx)
		require.NoError(t, err)
		assert.Empty(t, outfits)
	})

	t.Run("owner lists links with the collection name", func(t *testing.T) {
		links, err := env.shares.ListShareLinks(env.ctx)
		require.NoError(t, err)
		names := map[string]string{}
		for _, link := range links {
			names[link.Token] = link.Title()
		}
		assert.Equal(t, map[string]string{"collection": "Capsule", "outfit": "Capsule look", "expired": "Capsule"}, names)
	})

	t.Run("deleting the collection revokes its links", func(t *testing.T) {
		require.NoError(t, env.collections.DeleteCollection(env.ctx, c.ID))

		_, err := env.shares.GetShareOwner(shareContext(t.Context(), "collection"))
		require.ErrorIs(t, err, service.ErrNotFound)
		_, err = env.shares.GetShareOwner(shareContext(t.Context(), "outfit"))
		require.NoError(t, err)
	})
}

func TestIntegrationShareLinkTargetCheck(t *testing.T) {
	t.Parallel()

	env := newCollectionStoreEnv(t)
	c := env.createCollection(t, "Capsule")
	outfit := env.createOutfit(t, "Look", env.top.ID)

	tests := []struct {
		name       string
		outfitID   *uuid.UUID
		collection *uuid.UUID
		wantErr    bool
	}{
		{name: "both", outfitID: &outfit.ID, collection: &c.ID, wantErr: true},
		{name: "neither", wantErr: true},
		{name: "outfit only", outfitID: &outfit.ID},
		{name: "collection only", collection: &c.ID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.pool.Exec(env.ctx, `INSERT INTO share_links (user_id, token, outfit_id, collection_id) VALUES ($1, $2, $3, $4)`,
				env.owner, uuid.Must(uuid.NewV7()).String(), tt.outfitID, tt.collection)

			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, "share_links_one_target", pgErr.ConstraintName)
		})
	}
}

type collectionStoreEnv struct {
	pool        *pgxpool.Pool
	ctx         context.Context
	owner       uuid.UUID
	collections *store.CollectionStore
	items       *service.ItemService
	outfits     *service.OutfitService
	shares      *store.ShareStore
	top         service.Item
	jeans       service.Item
	shoes       service.Item
	bag         service.Item
}

func newCollectionStoreEnv(t *testing.T) collectionStoreEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	env := collectionStoreEnv{
		pool:        pool,
		owner:       createUser(t, pool),
		collections: store.NewCollectionStore(pool),
		items:       gothreadstest.NewItemService(pool),
		outfits:     newOutfitService(pool),
		shares:      store.NewShareStore(db.New(pool)),
	}
	env.ctx = authContext(t.Context(), env.owner)
	env.top = env.newItem(t, "White tee", "Tops")
	env.jeans = env.newItem(t, "Blue jeans", "Bottoms")
	env.shoes = env.newItem(t, "White trainers", "Shoes")
	env.bag = env.newItem(t, "Tote", "Accessories")
	return env
}

func (e collectionStoreEnv) newItem(t *testing.T, name, category string) service.Item {
	t.Helper()

	in := service.CreateItemInput{Name: name, Category: category}
	switch category {
	case "Tops":
		in.ImageURL = "/images/top.png"
	case "Shoes":
		in.ImageURL = "/images/shoes.png"
	case "Accessories":
		in.AccessoryType = "Bag"
	}
	item, err := e.items.CreateItem(e.ctx, e.owner, in)
	require.NoError(t, err)
	return item
}

func (e collectionStoreEnv) createCollection(t *testing.T, name string) service.Collection {
	t.Helper()

	c, err := e.collections.CreateCollection(e.ctx, service.CollectionWrite{UserID: e.owner, Name: name})
	require.NoError(t, err)
	return c
}

func (e collectionStoreEnv) createOutfit(t *testing.T, name string, ids ...uuid.UUID) service.Outfit {
	t.Helper()

	outfit, err := e.outfits.CreateOutfit(e.ctx, e.owner, service.CreateOutfitInput{Name: name, ItemIDs: ids})
	require.NoError(t, err)
	return outfit
}

func (e collectionStoreEnv) createLink(t *testing.T, params service.CreateShareLinkParams) {
	t.Helper()

	params.UserID = e.owner
	_, err := e.shares.CreateShareLink(e.ctx, params)
	require.NoError(t, err)
}
