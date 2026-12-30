package store_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitBatchQueries(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)

	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	shirt := createItem(t, ownerCtx, env.items, ownerID)
	jeans := createItem(t, ownerCtx, env.items, ownerID)
	mine := createOutfitWith(t, ownerCtx, queries, ownerID, "Mine", shirt.ID, jeans.ID)
	_, err := queries.CreateOutfitPhoto(ownerCtx, db.CreateOutfitPhotoParams{OutfitID: mine.ID, ImageUrl: "/images/first.jpg"})
	require.NoError(t, err)
	_, err = queries.CreateOutfitPhoto(ownerCtx, db.CreateOutfitPhotoParams{OutfitID: mine.ID, ImageUrl: "/images/second.jpg"})
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	hat := createItem(t, strangerCtx, env.items, strangerID)
	theirs := createOutfitWith(t, strangerCtx, queries, strangerID, "Theirs", hat.ID)
	_, err = queries.CreateOutfitPhoto(strangerCtx, db.CreateOutfitPhotoParams{OutfitID: theirs.ID, ImageUrl: "/images/theirs.jpg"})
	require.NoError(t, err)

	ids := []uuid.UUID{mine.ID, theirs.ID}

	tests := []struct {
		name      string
		assertion func(t *testing.T)
	}{
		{
			name: "items come back in outfit position order and only for the caller",
			assertion: func(t *testing.T) {
				rows, err := queries.ListOutfitItemsByOutfit(ownerCtx, ids)
				require.NoError(t, err)
				require.Len(t, rows, 2)
				assert.Equal(t, mine.ID, rows[0].OutfitID)
				assert.Equal(t, mine.ID, rows[1].OutfitID)
				assert.Equal(t, []uuid.UUID{shirt.ID, jeans.ID}, []uuid.UUID{rows[0].Item.ID, rows[1].Item.ID})
			},
		},
		{
			name: "cover is the latest photo and only for the caller",
			assertion: func(t *testing.T) {
				rows, err := queries.LatestOutfitPhotos(ownerCtx, ids)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				assert.Equal(t, mine.ID, rows[0].OutfitID)
				assert.Equal(t, "/images/second.jpg", rows[0].ImageUrl)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.assertion)
	}
}

func TestIntegrationHasOutfits(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	createOutfitWith(t, strangerCtx, queries, strangerID, "Theirs", createItem(t, strangerCtx, env.items, strangerID).ID)

	draftOnlyID := createUser(t, env.pool)
	draftOnlyCtx := authContext(t.Context(), draftOnlyID)
	_, err := queries.CreateOutfit(draftOnlyCtx, db.CreateOutfitParams{
		UserID: draftOnlyID, Name: "Draft", IsDraft: true, ItemIds: []uuid.UUID{createItem(t, draftOnlyCtx, env.items, draftOnlyID).ID}, Tags: []string{}, Seasons: []string{},
	})
	require.NoError(t, err)

	publishedID := createUser(t, env.pool)
	publishedCtx := authContext(t.Context(), publishedID)
	createOutfitWith(t, publishedCtx, queries, publishedID, "Mine", createItem(t, publishedCtx, env.items, publishedID).ID)

	tests := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{name: "another user's outfits are not visible", ctx: authContext(t.Context(), createUser(t, env.pool)), want: false},
		{name: "drafts do not count", ctx: draftOnlyCtx, want: false},
		{name: "a published outfit counts", ctx: publishedCtx, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newOutfitService(env.pool).HasOutfits(tt.ctx)
			require.NoError(t, err)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestIntegrationListOutfitsForItemArchived(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	boots := createItem(t, ctx, env.items, userID)
	createOutfitWith(t, ctx, queries, userID, "Everyday", shirt.ID, jeans.ID)
	createOutfitWith(t, ctx, queries, userID, "With old boots", shirt.ID, boots.ID)
	createOutfitWith(t, ctx, queries, userID, "Boots and jeans", jeans.ID, boots.ID)
	_, err := env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: boots.ID, Archived: true})
	require.NoError(t, err)

	tests := []struct {
		name   string
		itemID uuid.UUID
		want   []string
	}{
		{name: "active item hides outfits with an archived item", itemID: shirt.ID, want: []string{"Everyday"}},
		{name: "archived item keeps all its outfits", itemID: boots.ID, want: []string{"Boots and jeans", "With old boots"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newOutfitService(env.pool).ListOutfitsForItem(ctx, tt.itemID)
			require.NoError(t, err)

			names := make([]string, 0, len(got))
			for _, o := range got {
				names = append(names, o.Name)
			}
			assert.ElementsMatch(t, tt.want, names)
		})
	}
}

func TestIntegrationOutfitBatchHydration(t *testing.T) {
	t.Parallel()

	pool, log := gothreadstest.NewDBWithQueryLog(t)
	fx := seedBatchFixture(t, pool)
	outfits := newOutfitService(pool)

	hydrate := []string{"ListOutfitTags", "ListOutfitItemsByOutfit", "LatestOutfitPhotos"}
	tests := []struct {
		name      string
		call      func(ctx context.Context) ([]service.Outfit, error)
		wantNames []string
		wantLen   int
	}{
		{
			name: "outfits list",
			call: func(ctx context.Context) ([]service.Outfit, error) {
				return outfits.FilterOutfits(ctx, service.OutfitFilter{})
			},
			wantNames: append(append([]string{"ListOutfits"}, hydrate...), "ListOutfitWearStats"),
			wantLen:   batchOutfitCount + 1,
		},
		{
			name: "item page outfits",
			call: func(ctx context.Context) ([]service.Outfit, error) {
				return outfits.ListOutfitsForItem(ctx, fx.sharedItem)
			},
			wantNames: append(append([]string{"ListOutfitsForItem"}, hydrate...), "ListOutfitWearStats"),
			wantLen:   batchOutfitCount - fx.withArchived,
		},
		{
			name:      "search outfits",
			call:      func(ctx context.Context) ([]service.Outfit, error) { return outfits.SearchOutfits(ctx, "picnic", 20) },
			wantNames: append([]string{"SearchOutfits"}, hydrate...),
			wantLen:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log.Reset()
			got, err := tt.call(fx.ownerCtx)
			require.NoError(t, err)
			names := log.Names()

			assert.Equal(t, tt.wantNames, names)
			require.Len(t, got, tt.wantLen)
			for _, o := range got {
				assert.NotContains(t, fx.strangerOutfits, o.ID, "another user's outfit leaked")
				assert.NotEqual(t, fx.draft, o.ID, "draft outfit listed")
				want, err := outfits.GetOutfit(fx.ownerCtx, o.ID)
				require.NoError(t, err)
				assert.Equal(t, want.Items, o.Items, "items for %s", o.Name)
				assert.Equal(t, want.Cover, o.Cover, "cover for %s", o.Name)
				assert.Equal(t, want.Tags, o.Tags, "tags for %s", o.Name)
				if tt.name != "search outfits" {
					assert.Equal(t, want.WornCount, o.WornCount, "worn count for %s", o.Name)
					assert.True(t, want.LastWorn.Equal(o.LastWorn), "last worn for %s", o.Name)
				}
			}
		})
	}

	t.Run("drafts list loads items in one query", func(t *testing.T) {
		log.Reset()
		drafts, err := outfits.ListDraftOutfits(fx.ownerCtx, 50)
		require.NoError(t, err)

		assert.Equal(t, []string{"ListDraftOutfits", "ListOutfitTags", "ListOutfitItemsByOutfit"}, log.Names())
		require.Len(t, drafts, 1)
		assert.Equal(t, fx.draft, drafts[0].ID)
		want, err := outfits.GetOutfit(fx.ownerCtx, fx.draft)
		require.NoError(t, err)
		assert.Equal(t, want.Items, drafts[0].Items)
		assert.Empty(t, drafts[0].Cover)
	})

	t.Run("empty drafts list skips the batch queries", func(t *testing.T) {
		emptyCtx := authContext(t.Context(), createUser(t, pool))

		log.Reset()
		drafts, err := outfits.ListDraftOutfits(emptyCtx, 50)
		require.NoError(t, err)

		assert.Empty(t, drafts)
		assert.Equal(t, []string{"ListDraftOutfits"}, log.Names())
	})

	t.Run("query count does not grow with outfits", func(t *testing.T) {
		smallID := createUser(t, pool)
		smallCtx := authContext(t.Context(), smallID)
		items := gothreadstest.NewItemService(pool)
		item := createItem(t, smallCtx, items, smallID)
		queries := db.New(pool)
		for i := range 3 {
			createOutfitWith(t, smallCtx, queries, smallID, fmt.Sprintf("Small %d", i), item.ID)
		}

		log.Reset()
		small, err := outfits.FilterOutfits(smallCtx, service.OutfitFilter{})
		require.NoError(t, err)
		smallNames := log.Names()
		log.Reset()
		_, err = outfits.FilterOutfits(fx.ownerCtx, service.OutfitFilter{})
		require.NoError(t, err)

		assert.Len(t, small, 3)
		assert.Equal(t, smallNames, log.Names())
	})

	t.Run("covered outcomes are present in the fixture", func(t *testing.T) {
		got, err := outfits.FilterOutfits(fx.ownerCtx, service.OutfitFilter{})
		require.NoError(t, err)
		var covers, empty, archived, worn, tagged int
		for _, o := range got {
			if o.Cover != "" {
				covers++
			}
			if len(o.Items) == 0 {
				empty++
			}
			for _, item := range o.Items {
				if item.Archived {
					archived++
					break
				}
			}
			if o.WornCount > 0 {
				worn++
			}
			if len(o.Tags) > 0 {
				tagged++
			}
		}

		assert.Equal(t, 10, covers)
		assert.Equal(t, 1, empty)
		assert.GreaterOrEqual(t, archived, 2)
		assert.Equal(t, 6, worn)
		assert.Equal(t, 8, tagged)
	})
}

const batchOutfitCount = 40

type batchFixture struct {
	ownerCtx        context.Context
	sharedItem      uuid.UUID
	withArchived    int
	draft           uuid.UUID
	strangerOutfits []uuid.UUID
}

func seedBatchFixture(t *testing.T, pool *pgxpool.Pool) batchFixture {
	t.Helper()

	queries := db.New(pool)
	items := gothreadstest.NewItemService(pool)
	wear := store.NewWearStore(pool)

	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	owned := make([]uuid.UUID, 60)
	for i := range owned {
		item, err := items.CreateItem(ownerCtx, ownerID, service.CreateItemInput{Name: fmt.Sprintf("Item %02d", i), Category: "Tops"})
		require.NoError(t, err)
		owned[i] = item.ID
	}
	for _, id := range owned[55:] {
		_, err := queries.SetItemArchived(ownerCtx, db.SetItemArchivedParams{ID: id, Archived: true, LeftOn: pgtype.Date{Time: time.Now().UTC(), Valid: true}})
		require.NoError(t, err)
	}

	shared := owned[0]
	withArchived := 0
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i := range batchOutfitCount {
		ids := []uuid.UUID{owned[(i*7+3)%55+1], shared, owned[(i*3+11)%55+1], owned[(i*5+29)%55+1]}
		if i < 2 {
			ids[3] = owned[55+i]
		}
		if slices.ContainsFunc(ids, func(id uuid.UUID) bool { return slices.Contains(owned[55:], id) }) {
			withArchived++
		}
		name := fmt.Sprintf("Outfit %02d", i)
		if i < 3 {
			name = fmt.Sprintf("Picnic %d", i)
		}
		var tags []string
		if i < 8 {
			tags = []string{"weekend", fmt.Sprintf("tag%d", i%3)}
		}
		outfit, err := queries.CreateOutfit(ownerCtx, db.CreateOutfitParams{UserID: ownerID, Name: name, ItemIds: dedupe(ids), Tags: nonNil(tags), Seasons: []string{}})
		require.NoError(t, err)
		if i >= 10 && i < 20 {
			for p := range 2 {
				_, err := queries.CreateOutfitPhoto(ownerCtx, db.CreateOutfitPhotoParams{OutfitID: outfit.ID, ImageUrl: fmt.Sprintf("/images/%s-%d.jpg", outfit.ID, p)})
				require.NoError(t, err)
			}
		}
		if i >= 20 && i < 26 {
			for d := range i%3 + 1 {
				_, err := wear.SetOutfitDay(ownerCtx, worn(day.AddDate(0, 0, i*3+d), outfit.ID))
				require.NoError(t, err)
			}
		}
	}

	draft, err := queries.CreateOutfit(ownerCtx, db.CreateOutfitParams{UserID: ownerID, Name: "Picnic draft", IsDraft: true, ItemIds: []uuid.UUID{shared}, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)

	lone, err := items.CreateItem(ownerCtx, ownerID, service.CreateItemInput{Name: "Lone", Category: "Tops"})
	require.NoError(t, err)
	_, err = queries.CreateOutfit(ownerCtx, db.CreateOutfitParams{UserID: ownerID, Name: "Emptied", ItemIds: []uuid.UUID{lone.ID}, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
	require.NoError(t, items.DeleteItem(ownerCtx, lone.ID))

	strangerID := createUser(t, pool)
	strangerCtx := authContext(t.Context(), strangerID)
	hat := createItem(t, strangerCtx, items, strangerID)
	stranger := make([]uuid.UUID, 5)
	for i := range stranger {
		outfit := createOutfitWith(t, strangerCtx, queries, strangerID, fmt.Sprintf("Picnic stranger %d", i), hat.ID)
		_, err := queries.CreateOutfitPhoto(strangerCtx, db.CreateOutfitPhotoParams{OutfitID: outfit.ID, ImageUrl: "/images/stranger.jpg"})
		require.NoError(t, err)
		stranger[i] = outfit.ID
	}

	return batchFixture{ownerCtx: ownerCtx, sharedItem: shared, withArchived: withArchived, draft: draft.ID, strangerOutfits: stranger}
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func nonNil(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}
