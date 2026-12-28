package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/store/db"
)

func TestIntegrationListBuilderGopherItems(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	other := createUser(t, env.pool)
	ctx := authContext(t.Context(), owner)
	first := createItem(t, ctx, env.items, owner)
	second := createItem(t, ctx, env.items, owner)
	foreign := createItem(t, authContext(t.Context(), other), env.items, other)
	queries := db.New(env.owner)

	for _, tt := range []struct {
		name string
		ids  []uuid.UUID
		want []uuid.UUID
	}{
		{name: "owned pieces in input order", ids: []uuid.UUID{second.ID, foreign.ID, first.ID}, want: []uuid.UUID{second.ID, first.ID}},
		{name: "no foreign pieces", ids: []uuid.UUID{foreign.ID}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := queries.ListBuilderGopherItems(authContext(t.Context(), owner), db.ListBuilderGopherItemsParams{UserID: owner, ItemIds: tt.ids})

			require.NoError(t, err)
			var ids []uuid.UUID
			for _, row := range rows {
				ids = append(ids, row.ID)
			}
			assert.Equal(t, tt.want, ids)
		})
	}
}
