package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationShareRLS_TokenReadsOwnersRows(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	past := time.Now().Add(-time.Hour)
	future := time.Now().Add(time.Hour)

	tests := []struct {
		name      string
		token     string
		expiresAt *time.Time
		revoke    bool
		wantSee   bool
	}{
		{name: "live link without expiry", token: "live", wantSee: true},
		{name: "link before expiry", token: "future", expiresAt: &future, wantSee: true},
		{name: "expired link", token: "expired", expiresAt: &past},
		{name: "revoked link", token: "revoked", revoke: true},
		{name: "unknown token", token: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.token != "unknown" {
				link := env.createLink(t, tt.token, tt.expiresAt)
				if tt.revoke {
					require.NoError(t, env.shares.DeleteShareLink(env.ownerCtx, link.ID))
				}
			}
			ctx := shareContext(t.Context(), tt.token)

			items, err := env.items.ListItems(ctx)
			require.NoError(t, err)
			outfits, err := env.outfits.ListOutfits(ctx)
			require.NoError(t, err)
			_, itemErr := env.items.GetItem(ctx, env.item.ID)
			owner, ownerErr := env.shares.GetShareOwner(ctx)

			if !tt.wantSee {
				assert.Empty(t, items)
				assert.Empty(t, outfits)
				require.ErrorIs(t, itemErr, service.ErrItemNotFound)
				require.ErrorIs(t, ownerErr, service.ErrNotFound)
				return
			}
			require.Len(t, items, 1)
			assert.Equal(t, env.item.ID, items[0].ID)
			require.Len(t, outfits, 1)
			assert.Equal(t, env.outfit.ID, outfits[0].ID)
			require.NoError(t, itemErr)
			require.NoError(t, ownerErr)
			assert.Equal(t, service.ShareOwner{ID: env.ownerID, Name: "Test User", OutfitID: &env.outfit.ID}, owner)
		})
	}
}

func TestIntegrationShareRLS_ShareViewerReadsOutfitAndItemPhotos(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	env.createLink(t, "live", nil)

	_, err := env.pool.Exec(env.ownerCtx,
		`INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, '/images/items/coat-back.png')`,
		env.ownerID, env.item.ID)
	require.NoError(t, err)
	_, err = env.pool.Exec(env.ownerCtx,
		`INSERT INTO outfit_photos (user_id, outfit_id, image_url) VALUES ($1, $2, '/images/outfits/mirror.png')`,
		env.ownerID, env.outfit.ID)
	require.NoError(t, err)

	ctx := shareContext(t.Context(), "live")
	outfit, err := env.outfits.GetOutfit(ctx, env.outfit.ID)
	require.NoError(t, err)
	require.Len(t, outfit.Photos, 1)
	assert.Equal(t, "/images/outfits/mirror.png", outfit.Photos[0].ImageURL)
	assert.Equal(t, "/images/outfits/mirror.png", outfit.Cover)
	require.Len(t, outfit.Items, 1)
	require.Len(t, outfit.Items[0].Photos, 1)
	assert.Equal(t, "/images/items/coat-back.png", outfit.Items[0].Photos[0].ImageURL)
}

func TestIntegrationShareRLS_TokenCannotWrite(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	env.createLink(t, "live", nil)
	ctx := shareContext(t.Context(), "live")
	wear := store.NewWearStore(env.pool)

	writes := []struct {
		name string
		run  func() error
	}{
		{name: "create item", run: func() error {
			_, err := env.items.CreateItem(ctx, env.ownerID, service.CreateItemInput{Name: "Sneaky", Category: "Tops"})
			return err
		}},
		{name: "update item", run: func() error {
			_, err := env.items.UpdateItem(ctx, env.item.ID, service.UpdateItemInput{Name: "Hacked", Category: "Tops"})
			return err
		}},
		{name: "log wear", run: func() error {
			_, err := wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: env.item.ID, WornOn: time.Now(), Source: service.WearSourceManual})
			return err
		}},
		{name: "revoke a link", run: func() error {
			return env.shares.DeleteShareLink(ctx, env.createLink(t, "other", nil).ID)
		}},
	}

	for _, tt := range writes {
		t.Run(tt.name, func(t *testing.T) {
			require.Error(t, tt.run())
		})
	}

	links, err := env.shares.ListShareLinks(ctx)
	require.NoError(t, err)
	assert.Empty(t, links, "share viewers cannot list links")

	links, err = env.shares.ListShareLinks(env.ownerCtx)
	require.NoError(t, err)
	assert.Len(t, links, 2, "nothing was revoked")

	require.NoError(t, env.items.DeleteItem(ctx, env.item.ID))
	got, err := env.items.GetItem(env.ownerCtx, env.item.ID)
	require.NoError(t, err)
	assert.Equal(t, env.item.Name, got.Name)
	assert.Zero(t, got.WearCount)
}

func TestIntegrationShareRLS_TokenDoesNotLeakOtherUsers(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	env.createLink(t, "live", nil)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	strangerItem := createItem(t, strangerCtx, env.items, strangerID)

	ctx := shareContext(t.Context(), "live")
	items, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, env.item.ID, items[0].ID)

	_, err = env.items.GetItem(ctx, strangerItem.ID)
	require.ErrorIs(t, err, service.ErrItemNotFound)

	items, err = env.items.ListItems(strangerCtx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, strangerItem.ID, items[0].ID)
}

type shareRLSEnv struct {
	pool     *pgxpool.Pool
	items    *service.ItemService
	outfits  *service.OutfitService
	shares   *store.ShareStore
	ownerID  uuid.UUID
	ownerCtx context.Context
	item     service.Item
	outfit   service.Outfit
}

func setupShareRLS(t *testing.T) shareRLSEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	env := shareRLSEnv{
		pool:    pool,
		items:   gothreadstest.NewItemService(pool),
		outfits: newOutfitService(pool),
		shares:  store.NewShareStore(queries),
		ownerID: createUser(t, pool),
	}
	env.ownerCtx = authContext(t.Context(), env.ownerID)
	env.item = createItem(t, env.ownerCtx, env.items, env.ownerID)
	outfit, err := env.outfits.CreateOutfit(env.ownerCtx, env.ownerID, service.CreateOutfitInput{Name: "Weekend", ItemIDs: []uuid.UUID{env.item.ID}})
	require.NoError(t, err)
	env.outfit = outfit
	return env
}

func (e shareRLSEnv) createLink(t *testing.T, token string, expiresAt *time.Time) service.ShareLink {
	t.Helper()

	link, err := e.shares.CreateShareLink(e.ownerCtx, service.CreateShareLinkParams{
		UserID: e.ownerID, Token: token, ExpiresAt: expiresAt, OutfitID: &e.outfit.ID,
	})
	require.NoError(t, err)
	return link
}

func shareContext(ctx context.Context, token string) context.Context {
	return identity.SetShareInContext(ctx, identity.Share{Token: token})
}
