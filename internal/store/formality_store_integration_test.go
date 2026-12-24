package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationReviewItemFormality(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	formality := store.NewFormalityStore(env.pool)
	unset := createItem(t, ctx, env.items, userID)
	set, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Blazer", Category: "Outerwear", Formality: "smart"})
	require.NoError(t, err)
	declined := createItem(t, ctx, env.items, userID)
	archived := createItem(t, ctx, env.items, userID)
	_, err = env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: archived.ID, Archived: true})
	require.NoError(t, err)

	n, err := formality.ReviewItemFormality(ctx, []service.FormalitySuggestion{
		{ItemID: unset.ID, Formality: "casual"},
		{ItemID: set.ID, Formality: "formal"},
		{ItemID: declined.ID},
		{ItemID: archived.ID, Formality: "casual"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	tests := []struct {
		name         string
		id           uuid.UUID
		want         *string
		wantReviewed bool
	}{
		{name: "unset item gets the value", id: unset.ID, want: new("casual"), wantReviewed: true},
		{name: "set item keeps its value", id: set.ID, want: new("smart"), wantReviewed: true},
		{name: "none only stamps", id: declined.ID, wantReviewed: true},
		{name: "archived is untouched", id: archived.ID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got *string
			var reviewed bool
			require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT formality, formality_reviewed_at IS NOT NULL FROM items WHERE id = $1`, tt.id).Scan(&got, &reviewed))

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantReviewed, reviewed)
		})
	}
}

func TestIntegrationListItemsMissingFormality(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	formality := store.NewFormalityStore(env.pool)
	older := createItem(t, ctx, env.items, userID)
	draft, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Imported", IsDraft: true, Materials: []service.Material{{Name: "Wool"}}})
	require.NoError(t, err)
	_, err = env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Set", Category: "Tops", Formality: "smart"})
	require.NoError(t, err)
	archived := createItem(t, ctx, env.items, userID)
	_, err = env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: archived.ID, Archived: true})
	require.NoError(t, err)
	reviewed := createItem(t, ctx, env.items, userID)
	_, err = formality.ReviewItemFormality(ctx, []service.FormalitySuggestion{{ItemID: reviewed.ID}})
	require.NoError(t, err)
	_ = createItem(t, authContext(t.Context(), otherID), env.items, otherID)

	missing, err := formality.ListItemsMissingFormality(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{draft.ID, older.ID}, itemIDs(missing))
	assert.Equal(t, []service.Material{{Name: "Wool"}}, missing[0].Materials)

	limited, err := formality.ListItemsMissingFormality(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{draft.ID}, itemIDs(limited))

	count, err := formality.CountItemsMissingFormality(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	pending, err := formality.ListPendingFormalityItems(ctx, []uuid.UUID{older.ID, archived.ID, reviewed.ID})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{older.ID}, itemIDs(pending))
}
