package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationCountWardrobeItems(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)

	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	for _, level := range []int16{4, 5, 1, 2, 3} {
		setFit(t, ownerCtx, queries, createItem(t, ownerCtx, env.items, ownerID).ID, level)
	}
	createItem(t, ownerCtx, env.items, ownerID)
	draft := createItem(t, ownerCtx, env.items, ownerID)
	_, err := env.items.SetItemDraft(ownerCtx, draft.ID, true)
	require.NoError(t, err)
	archivedFit := createItem(t, ownerCtx, env.items, ownerID)
	setFit(t, ownerCtx, queries, archivedFit.ID, 5)
	for _, id := range []uuid.UUID{archivedFit.ID, createItem(t, ownerCtx, env.items, ownerID).ID} {
		_, err := env.items.SetItemArchived(ownerCtx, service.SetItemArchivedInput{ItemID: id, Archived: true})
		require.NoError(t, err)
	}

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	setFit(t, strangerCtx, queries, createItem(t, strangerCtx, env.items, strangerID).ID, 5)
	_, err = env.items.SetItemArchived(strangerCtx, service.SetItemArchivedInput{ItemID: createItem(t, strangerCtx, env.items, strangerID).ID, Archived: true})
	require.NoError(t, err)

	tests := []struct {
		name string
		ctx  context.Context
		want service.WardrobeCounts
	}{
		{
			name: "counts archived items and fit over active items including drafts",
			ctx:  ownerCtx,
			want: service.WardrobeCounts{Archived: 2, Fit: map[service.FitFilter]int{
				service.FitFilterGood: 2, service.FitFilterPoor: 2, service.FitFilterUnset: 2,
			}},
		},
		{
			name: "a user with no items sees zero counts",
			ctx:  authContext(t.Context(), createUser(t, env.pool)),
			want: service.WardrobeCounts{Fit: map[service.FitFilter]int{
				service.FitFilterGood: 0, service.FitFilterPoor: 0, service.FitFilterUnset: 0,
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.CountWardrobeItems(tt.ctx)
			require.NoError(t, err)

			assert.Equal(t, tt.want, got)
		})
	}
}

func setFit(t *testing.T, ctx context.Context, queries *db.Queries, itemID uuid.UUID, level int16) {
	t.Helper()

	setBy := "you"
	_, err := queries.SetItemFit(ctx, db.SetItemFitParams{Level: &level, SetBy: &setBy, ItemID: itemID})
	require.NoError(t, err)
}
