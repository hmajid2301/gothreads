package store_test

import (
	"bytes"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitCreateAtomic(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		invalid bool
	}{
		{name: "second item fails", invalid: true},
		{name: "items keep input order"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := setupWearStore(t)
			owner := createUser(t, env.pool)
			ctx := authContext(t.Context(), owner)
			svc := service.NewOutfitService(nil, db.New(env.pool), nil, nil, nil, nil, nil)
			first := createItem(t, ctx, env.items, owner).ID
			second := uuid.Must(uuid.NewV7())
			if !tt.invalid {
				second = createItem(t, ctx, env.items, owner).ID
				if bytes.Compare(first[:], second[:]) < 0 {
					first, second = second, first
				}
			}

			outfit, err := svc.CreateOutfit(ctx, owner, service.CreateOutfitInput{
				Name: "Audit outfit", Tags: []string{"work"}, ItemIDs: []uuid.UUID{first, second},
			})
			if tt.invalid {
				require.Error(t, err)
				rows, err := svc.ListOutfits(ctx)
				require.NoError(t, err)
				require.Empty(t, rows)
				tags, err := svc.ListTagCounts(ctx)
				require.NoError(t, err)
				require.Empty(t, tags)
				return
			}
			require.NoError(t, err)
			require.Len(t, outfit.Items, 2)
			require.Equal(t, first, outfit.Items[0].ID)
			require.Equal(t, second, outfit.Items[1].ID)
			require.Equal(t, []string{"work"}, outfit.Tags)
		})
	}
}
