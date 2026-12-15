package store_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationDrafts(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	queries := db.New(env.pool)
	outfits := store.NewOutfitStore(queries)
	uploads := store.NewItemUploadStore(queries)
	appender := store.NewOutfitItemAppender(queries)

	tests := []struct {
		name  string
		check func(t *testing.T)
	}{
		{name: "draft item with empty category inserts", check: func(t *testing.T) {
			_, err := env.pool.Exec(ctx, `INSERT INTO items (user_id, name, category, is_draft) VALUES ($1, 'Imported', '', true)`, userID)
			require.NoError(t, err)
			drafts, err := queries.ListDraftItems(ctx, 10)
			require.NoError(t, err)
			require.Len(t, drafts, 1)
			assert.True(t, drafts[0].IsDraft)
		}},
		{name: "finished item with empty category fails", check: func(t *testing.T) {
			_, err := env.pool.Exec(ctx, `INSERT INTO items (user_id, name, category) VALUES ($1, 'Bad', '')`, userID)
			assertCheckViolation(t, err, "items_category_unless_draft")
		}},
		{name: "set item draft toggles flag", check: func(t *testing.T) {
			item := createItem(t, ctx, env.items, userID)
			got, err := queries.SetItemDraft(ctx, db.SetItemDraftParams{ID: item.ID, IsDraft: true})
			require.NoError(t, err)
			assert.True(t, got.IsDraft)
			got, err = queries.SetItemDraft(ctx, db.SetItemDraftParams{ID: item.ID, IsDraft: false})
			require.NoError(t, err)
			assert.False(t, got.IsDraft)
		}},
		{name: "draft outfit lists only as draft", check: func(t *testing.T) {
			finished, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Finished"})
			require.NoError(t, err)
			var draftID uuid.UUID
			require.NoError(t, env.pool.QueryRow(ctx, `INSERT INTO outfits (user_id, name, is_draft) VALUES ($1, '', true) RETURNING id`, userID).Scan(&draftID))

			listed, err := outfits.ListOutfits(ctx, service.OutfitFilter{})
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, finished.ID, listed[0].ID)
			assert.False(t, listed[0].IsDraft)

			drafts, err := queries.ListDraftOutfits(ctx, 10)
			require.NoError(t, err)
			require.Len(t, drafts, 1)
			assert.Equal(t, draftID, drafts[0].ID)

			n, err := queries.DeleteOutfitDraft(ctx, finished.ID)
			require.NoError(t, err)
			assert.Zero(t, n, "finished outfits are not deleted as drafts")
			n, err = queries.DeleteOutfitDraft(ctx, draftID)
			require.NoError(t, err)
			assert.EqualValues(t, 1, n)
		}},
		{name: "finished outfit with empty name fails", check: func(t *testing.T) {
			_, err := env.pool.Exec(ctx, `INSERT INTO outfits (user_id, name) VALUES ($1, '')`, userID)
			assertCheckViolation(t, err, "outfits_name_unless_draft")
		}},
		{name: "set outfit draft publishes", check: func(t *testing.T) {
			var id uuid.UUID
			require.NoError(t, env.pool.QueryRow(ctx, `INSERT INTO outfits (user_id, name, is_draft) VALUES ($1, 'Soon', true) RETURNING id`, userID).Scan(&id))
			got, err := queries.SetOutfitDraft(ctx, db.SetOutfitDraftParams{ID: id, IsDraft: false})
			require.NoError(t, err)
			assert.False(t, got.IsDraft)
		}},
		{name: "recent jobs by kinds newest first", check: func(t *testing.T) {
			for _, kind := range []string{"item.analyze_upload", "item.import_link", "outfit.suggest"} {
				_, err := uploads.CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: kind, Label: kind, Status: "queued", Payload: []byte(`{}`)})
				require.NoError(t, err)
			}
			got, err := uploads.ListRecentJobsByKinds(ctx, userID, []string{"item.analyze_upload", "item.import_link"}, 10)
			require.NoError(t, err)
			require.Len(t, got, 2)
			assert.Equal(t, "item.import_link", got[0].Kind)
			assert.Equal(t, "item.analyze_upload", got[1].Kind)

			require.NoError(t, uploads.UpdateJobPayload(ctx, got[0].ID, []byte(`{"stage":"fetching"}`)))
			got, err = uploads.ListRecentJobsByKinds(ctx, userID, []string{"item.import_link"}, 10)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.JSONEq(t, `{"stage":"fetching"}`, string(got[0].Payload))
		}},
		{name: "create draft item with empty category", check: func(t *testing.T) {
			item, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Imported", IsDraft: true})
			require.NoError(t, err)
			assert.True(t, item.IsDraft)
			assert.Empty(t, item.Category)
		}},
		{name: "update item clears draft", check: func(t *testing.T) {
			item, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Imported", IsDraft: true})
			require.NoError(t, err)
			updated, err := env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Imported", Category: "Tops"})
			require.NoError(t, err)
			assert.False(t, updated.IsDraft)
		}},
		{name: "get job by id for owner", check: func(t *testing.T) {
			created, err := uploads.CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: "item.import_link", Label: "x", Status: "queued", Payload: []byte(`{}`)})
			require.NoError(t, err)
			got, err := uploads.GetJob(ctx, userID, created.ID)
			require.NoError(t, err)
			assert.Equal(t, created.ID, got.ID)
			_, err = uploads.GetJob(ctx, userID, uuid.Must(uuid.NewV7()))
			require.ErrorIs(t, err, service.ErrNotFound)
		}},
		{name: "get item job joins the created item", check: func(t *testing.T) {
			item := createItem(t, ctx, env.items, userID)
			created, err := uploads.CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: "item.import_link", Label: "x", Status: "queued", Payload: []byte(`{}`)})
			require.NoError(t, err)
			require.NoError(t, uploads.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: created.ID, Result: []byte(`{}`), ResourceType: "item", ResourceID: item.ID}))
			got, err := uploads.GetItemJob(ctx, userID, created.ID)
			require.NoError(t, err)
			assert.True(t, got.HasResource)
			assert.Equal(t, item.Name, got.ItemName)
			assert.Equal(t, item.Category, got.ItemCategory)
			_, err = uploads.GetItemJob(ctx, userID, uuid.Must(uuid.NewV7()))
			require.ErrorIs(t, err, service.ErrNotFound)
		}},
		{name: "append item to outfit goes last", check: func(t *testing.T) {
			first := createItem(t, ctx, env.items, userID)
			second := createItem(t, ctx, env.items, userID)
			outfit, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Append", IsDraft: true})
			require.NoError(t, err)
			require.NoError(t, outfits.AddItemToOutfit(ctx, service.AddItemToOutfitParams{OutfitID: outfit.ID, ItemID: first.ID, Position: 3}))
			require.NoError(t, appender.AddItemToOutfit(ctx, outfit.ID, second.ID))
			require.NoError(t, appender.AddItemToOutfit(ctx, outfit.ID, second.ID))
			items, err := outfits.GetOutfitItems(ctx, outfit.ID)
			require.NoError(t, err)
			require.Len(t, items, 2)
			assert.Equal(t, second.ID, items[1].ID)
		}},
		{name: "finished outfit is not a draft", check: func(t *testing.T) {
			finished, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Finished"})
			require.NoError(t, err)
			draft, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, IsDraft: true})
			require.NoError(t, err)

			exists, err := appender.DraftOutfitExists(ctx, finished.ID)
			require.NoError(t, err)
			assert.False(t, exists)
			exists, err = appender.DraftOutfitExists(ctx, draft.ID)
			require.NoError(t, err)
			assert.True(t, exists)
		}},
		{name: "append to another user's outfit is not found", check: func(t *testing.T) {
			ownerID := createUser(t, env.pool)
			ownerCtx := authContext(t.Context(), ownerID)
			outfit, err := outfits.CreateOutfit(ownerCtx, service.CreateOutfitParams{UserID: ownerID, Name: "Theirs", IsDraft: true})
			require.NoError(t, err)
			mine := createItem(t, ctx, env.items, userID)

			exists, err := appender.DraftOutfitExists(ctx, outfit.ID)
			require.NoError(t, err)
			assert.False(t, exists)
			exists, err = appender.DraftOutfitExists(ownerCtx, outfit.ID)
			require.NoError(t, err)
			assert.True(t, exists)

			err = appender.AddItemToOutfit(ctx, outfit.ID, mine.ID)
			require.ErrorIs(t, err, service.ErrOutfitNotFound)
			var count int
			require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT count(*) FROM outfit_items WHERE outfit_id = $1`, outfit.ID).Scan(&count))
			assert.Zero(t, count)
		}},
		{name: "draft-only update skips finished outfits and publish clears flag", check: func(t *testing.T) {
			item := createItem(t, ctx, env.items, userID)
			finished, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, Name: "Done"})
			require.NoError(t, err)
			_, err = outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: finished.ID, Name: "", ItemIDs: []uuid.UUID{item.ID}, OnlyDraft: true})
			require.ErrorIs(t, err, service.ErrNotFound)

			draft, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, IsDraft: true})
			require.NoError(t, err)
			assert.True(t, draft.IsDraft)
			saved, err := outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: draft.ID, ItemIDs: []uuid.UUID{item.ID}, OnlyDraft: true})
			require.NoError(t, err)
			assert.True(t, saved.IsDraft)
			published, err := outfits.UpdateOutfit(ctx, service.UpdateOutfitParams{ID: draft.ID, Name: "Ready", ItemIDs: []uuid.UUID{item.ID}, OnlyDraft: true, Publish: true})
			require.NoError(t, err)
			assert.False(t, published.IsDraft)
			require.ErrorIs(t, outfits.DeleteOutfitDraft(ctx, draft.ID), service.ErrNotFound)
		}},
		{name: "import retry is claimed once", check: func(t *testing.T) {
			failed, err := uploads.CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: service.ItemImportLinkJobKind, Label: "x", Status: "failed", Payload: []byte(`{"source_url":"https://shop.example/p"}`)})
			require.NoError(t, err)
			first, second := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

			claimed, err := uploads.ClaimImportRetry(ctx, failed.ID, first)
			require.NoError(t, err)
			assert.True(t, claimed)
			claimed, err = uploads.ClaimImportRetry(ctx, failed.ID, second)
			require.NoError(t, err)
			assert.False(t, claimed)

			job, err := uploads.GetJob(ctx, userID, failed.ID)
			require.NoError(t, err)
			assert.JSONEq(t, fmt.Sprintf(`{"source_url":"https://shop.example/p","retried_as":%q}`, first), string(job.Payload))
		}},
		{name: "draft outfit cannot go on the calendar", check: func(t *testing.T) {
			draft, err := outfits.CreateOutfit(ctx, service.CreateOutfitParams{UserID: userID, IsDraft: true})
			require.NoError(t, err)
			_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), OutfitID: draft.ID, Status: service.OutfitDayPlanned})
			require.ErrorIs(t, err, service.ErrNotFound)
		}},
		{name: "share link requires outfit", check: func(t *testing.T) {
			_, err := env.pool.Exec(ctx, `INSERT INTO share_links (user_id, token_hash) VALUES ($1, $2)`, userID, []byte("hash"))
			assertCheckViolation(t, err, "share_links_outfit_required")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t)
		})
	}
}

func assertCheckViolation(t *testing.T, err error, constraint string) {
	t.Helper()

	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, "23514", pgErr.Code)
	assert.Equal(t, constraint, pgErr.ConstraintName)
}
