package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationOutfitDraftAtomicity(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	ctx := authContext(t.Context(), owner)
	svc := newOutfitService(env.pool)
	first := createItem(t, ctx, env.items, owner).ID
	second := createItem(t, ctx, env.items, owner).ID
	missing := uuid.Must(uuid.NewV7())
	draftInput := service.CreateOutfitInput{
		Tags: []string{"work"}, ItemIDs: []uuid.UUID{second, first, second},
	}
	invalidInput := service.CreateOutfitInput{
		Name: "Invalid draft", Tags: []string{"new"}, ItemIDs: []uuid.UUID{second, missing},
	}

	_, err := svc.CreateDraft(ctx, owner, invalidInput)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23503", pgErr.Code)
	var count int
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT count(*) FROM outfits`).Scan(&count))
	require.Zero(t, count)

	draft, err := svc.CreateDraft(ctx, owner, draftInput)
	require.NoError(t, err)
	require.True(t, draft.IsDraft)
	require.Empty(t, draft.Name)
	require.Equal(t, []string{"work"}, draft.Tags)
	require.Len(t, draft.Items, 2)
	require.Equal(t, first, draft.Items[0].ID)
	require.Equal(t, second, draft.Items[1].ID)

	for _, tt := range []struct {
		name   string
		mutate func() (service.Outfit, error)
	}{
		{name: "save", mutate: func() (service.Outfit, error) { return svc.SaveDraft(ctx, draft.ID, invalidInput) }},
		{name: "publish", mutate: func() (service.Outfit, error) { return svc.PublishDraft(ctx, draft.ID, invalidInput) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.mutate()
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			require.Equal(t, "23503", pgErr.Code)
			got, err := svc.ListDraftOutfits(ctx, 10)
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, draft.ID, got[0].ID)
			require.True(t, got[0].IsDraft)
			require.Empty(t, got[0].Name)
			require.Equal(t, draft.Tags, got[0].Tags)
			require.Equal(t, draft.Items, got[0].Items)
		})
	}

	cleared, err := svc.SaveDraft(ctx, draft.ID, service.CreateOutfitInput{})
	require.NoError(t, err)
	require.True(t, cleared.IsDraft)
	require.Empty(t, cleared.Items)
	require.Empty(t, cleared.Tags)
}
