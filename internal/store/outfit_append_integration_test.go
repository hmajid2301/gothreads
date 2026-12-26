package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationAppendItemAfterPublish(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		publish    bool
		concurrent bool
	}{
		{name: "still a draft"},
		{name: "published after import was queued", publish: true},
		{name: "publication commits while attachment waits", publish: true, concurrent: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := setupWearStore(t)
			owner := createUser(t, env.pool)
			ctx, cancel := context.WithTimeout(authContext(t.Context(), owner), 8*time.Second)
			defer cancel()
			queries := db.New(env.pool)
			outfits := newOutfitService(env.pool)
			appender := store.NewOutfitItemAppender(queries)
			selected := createItem(t, ctx, env.items, owner)
			imported := createItem(t, ctx, env.items, owner)
			input := service.CreateOutfitInput{Name: "Weekend", ItemIDs: []uuid.UUID{selected.ID}}
			draft, err := outfits.CreateDraft(ctx, owner, input)
			require.NoError(t, err)
			exists, err := appender.OutfitExists(ctx, draft.ID)
			require.NoError(t, err)
			require.True(t, exists)
			if tt.concurrent {
				publisher, beginErr := env.pool.Begin(ctx)
				require.NoError(t, beginErr)
				defer func() { _ = publisher.Rollback(t.Context()) }()
				_, publishErr := publisher.Exec(ctx, "UPDATE outfits SET is_draft = false WHERE id = $1", draft.ID)
				require.NoError(t, publishErr)
				done := make(chan error, 1)
				go func() { done <- appender.AddItemToOutfit(ctx, draft.ID, imported.ID) }()
				waitForWriter(t, ctx, env.pool, publisher.Conn().PgConn().PID(), done)
				require.NoError(t, publisher.Commit(ctx))
				err = <-done
			} else {
				if tt.publish {
					_, err := outfits.PublishDraft(ctx, draft.ID, input)
					require.NoError(t, err)
				}
				err = appender.AddItemToOutfit(ctx, draft.ID, imported.ID)
			}
			require.NoError(t, err)
			items, err := queries.GetOutfitItems(ctx, draft.ID)
			require.NoError(t, err)
			require.Len(t, items, 2)
			require.Equal(t, selected.ID, items[0].Item.ID)
			require.Equal(t, imported.ID, items[1].Item.ID)
		})
	}
}

func TestIntegrationAddItemToSavedOutfit(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		keepAdded bool
		wantItems int
	}{
		{name: "save keeping the added item", keepAdded: true, wantItems: 2},
		{name: "save after removing the added item", wantItems: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := setupWearStore(t)
			owner := createUser(t, env.pool)
			ctx := authContext(t.Context(), owner)
			queries := db.New(env.pool)
			outfits := newOutfitService(env.pool)
			appender := store.NewOutfitItemAppender(queries)
			original := createItem(t, ctx, env.items, owner)
			imported := createItem(t, ctx, env.items, owner)
			saved := createOutfitWith(t, ctx, queries, owner, "Saved", original.ID)
			require.False(t, saved.IsDraft)

			exists, err := appender.OutfitExists(ctx, saved.ID)
			require.NoError(t, err)
			require.True(t, exists)
			require.NoError(t, appender.AddItemToOutfit(ctx, saved.ID, imported.ID))
			items, err := queries.GetOutfitItems(ctx, saved.ID)
			require.NoError(t, err)
			require.Len(t, items, 2)
			require.Equal(t, imported.ID, items[1].Item.ID)

			itemIDs := []uuid.UUID{original.ID}
			if tt.keepAdded {
				itemIDs = append(itemIDs, imported.ID)
			}
			_, err = outfits.UpdateOutfit(ctx, saved.ID, service.CreateOutfitInput{Name: "Saved", ItemIDs: itemIDs})
			require.NoError(t, err)
			items, err = queries.GetOutfitItems(ctx, saved.ID)
			require.NoError(t, err)
			require.Len(t, items, tt.wantItems)
			require.Equal(t, original.ID, items[0].Item.ID)
		})
	}
}

func TestIntegrationDraftUpdateReplacesConcurrentlyAttachedItems(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		publish bool
	}{
		{name: "save"},
		{name: "publish", publish: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := setupWearStore(t)
			owner := createUser(t, env.pool)
			ctx, cancel := context.WithTimeout(authContext(t.Context(), owner), 8*time.Second)
			defer cancel()
			outfits := newOutfitService(env.pool)
			selected := createItem(t, ctx, env.items, owner)
			imported := createItem(t, ctx, env.items, owner)
			input := service.CreateOutfitInput{Name: "Weekend", ItemIDs: []uuid.UUID{selected.ID}}
			draft, err := outfits.CreateDraft(ctx, owner, input)
			require.NoError(t, err)

			attachment, err := env.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = attachment.Rollback(t.Context()) }()
			appender := store.NewOutfitItemAppender(db.New(attachment))
			require.NoError(t, appender.AddItemToOutfit(ctx, draft.ID, imported.ID))

			done := make(chan error, 1)
			go func() {
				if tt.publish {
					_, err := outfits.PublishDraft(ctx, draft.ID, input)
					done <- err
					return
				}
				_, err := outfits.SaveDraft(ctx, draft.ID, input)
				done <- err
			}()
			waitForWriter(t, ctx, env.pool, attachment.Conn().PgConn().PID(), done)
			require.NoError(t, attachment.Commit(ctx))
			require.NoError(t, <-done)
			outfit, err := outfits.GetOutfit(ctx, draft.ID)
			require.NoError(t, err)
			require.Equal(t, !tt.publish, outfit.IsDraft)
			require.Len(t, outfit.Items, 1)
			require.Equal(t, selected.ID, outfit.Items[0].ID)
		})
	}
}
