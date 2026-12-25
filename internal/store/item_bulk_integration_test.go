package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemBulkStore(t *testing.T) {
	t.Parallel()

	bulkLeftOn := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		input    func(ids []uuid.UUID) service.BulkItemsInput
		want     int
		archived []int
		check    func(t *testing.T, got []service.Item)
		archive  func(ids []uuid.UUID) []uuid.UUID
		foreign  bool
	}{
		{
			name: "favourite",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkFavourite, IDs: ids}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.True(t, it.Favourite)
				}
			},
		},
		{
			name: "archive",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkArchive, IDs: ids, LeftOn: bulkLeftOn}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.True(t, it.Archived)
				}
			},
			archive: func(ids []uuid.UUID) []uuid.UUID { return ids },
		},
		{
			name: "archive reports only previously active items",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkArchive, IDs: ids, LeftOn: bulkLeftOn}
			},
			archived: []int{0},
			want:     1,
			archive:  func(ids []uuid.UUID) []uuid.UUID { return ids[1:] },
			check: func(t *testing.T, got []service.Item) {
				assert.True(t, got[0].Archived)
				assert.Equal(t, "too small", got[0].ArchivedNote)
				assert.True(t, got[1].Archived)
			},
		},
		{
			name: "archive with destination only sets it on newly archived rows",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkArchive, IDs: ids, Destination: "donated", Why: "not_my_style", LeftOn: bulkLeftOn}
			},
			archived: []int{0},
			want:     1,
			archive:  func(ids []uuid.UUID) []uuid.UUID { return ids[1:] },
			check: func(t *testing.T, got []service.Item) {
				assert.Equal(t, "sold", got[0].Archive.Destination)
				assert.Equal(t, "donated", got[1].Archive.Destination)
				assert.Equal(t, "not_my_style", got[1].Archive.Why)
				require.NotNil(t, got[1].Archive.LeftOn)
				assert.Equal(t, bulkLeftOn, *got[1].Archive.LeftOn)
			},
		},
		{
			name: "unarchive clears the note",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkUnarchive, IDs: ids}
			},
			archived: []int{0, 1},
			want:     2,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.False(t, it.Archived)
					assert.Empty(t, it.ArchivedNote)
					assert.Equal(t, service.ArchiveDetails{}, it.Archive)
				}
			},
		},
		{
			name: "another user's items are not archived",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkArchive, IDs: ids, LeftOn: bulkLeftOn}
			},
			foreign: true,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.False(t, it.Archived)
				}
			},
		},
		{
			name: "another user's items are not unarchived",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkUnarchive, IDs: ids}
			},
			archived: []int{0, 1},
			foreign:  true,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.True(t, it.Archived)
					assert.Equal(t, "too small", it.ArchivedNote)
					assert.Equal(t, "sold", it.Archive.Destination)
				}
			},
		},
		{
			name: "washed",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkWashed, IDs: ids}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.Zero(t, it.Laundry.WearsSinceWash)
				}
			},
		},
		{
			name: "in wash",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkInWash, IDs: ids}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				for _, it := range got {
					assert.True(t, it.InWash)
				}
			},
		},
		{
			name: "add seasons keeps canonical order",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkAddSeasons, IDs: ids, Seasons: []string{"spring", "winter"}}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				assert.Equal(t, []string{"spring", "summer", "winter"}, got[0].Seasons)
				assert.Equal(t, []string{"spring", "winter"}, got[1].Seasons)
			},
		},
		{
			name: "remove seasons",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkRemoveSeasons, IDs: ids, Seasons: []string{"summer"}}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				assert.Empty(t, got[0].Seasons)
			},
		},
		{
			name: "category to shoes clears sizes that no longer fit",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkSetCategory, IDs: ids, Category: "Shoes"}
			},
			want: 2,
			check: func(t *testing.T, got []service.Item) {
				assert.Equal(t, "Shoes", got[0].Category)
				assert.Nil(t, got[0].Size.Main, "letter size is not a shoe size")
				assert.Empty(t, got[0].Size.Fit)
				assert.Equal(t, "Shoes", got[1].Category)
				require.NotNil(t, got[1].Size.Main, "other sizes are valid everywhere")
				assert.Equal(t, service.SizeOther, got[1].Size.Main.System)
				assert.Empty(t, got[1].AccessoryType, "accessory type only applies to accessories")
			},
		},
		{
			name: "delete",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkDelete, IDs: ids}
			},
			want: 2,
		},
		{
			name: "another user's items are untouched",
			input: func(ids []uuid.UUID) service.BulkItemsInput {
				return service.BulkItemsInput{Action: service.BulkDelete, IDs: ids}
			},
			foreign: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			items := gothreadstest.NewItemService(pool)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			shirt, err := items.CreateItem(ctx, owner, service.CreateItemInput{
				Name: "Shirt", Category: "Tops", Seasons: []string{"summer"},
				Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}, Fit: service.FitSmall},
			})
			require.NoError(t, err)
			belt, err := items.CreateItem(ctx, owner, service.CreateItemInput{
				Name: "Belt", Category: "Accessories", AccessoryType: "Belt",
				Size: service.ItemSize{Main: &service.Size{System: service.SizeOther, Value: "85cm"}},
			})
			require.NoError(t, err)
			_, err = pool.Exec(t.Context(), `UPDATE items SET wears_since_wash = 3`)
			require.NoError(t, err)
			ids := []uuid.UUID{shirt.ID, belt.ID}
			for _, i := range tt.archived {
				_, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: ids[i], Archived: true, Note: "too small", Details: service.ArchiveDetails{
					Destination: "sold", Why: "doesnt_fit", Amount: &service.Money{Minor: 1000, Currency: "GBP"},
				}})
				require.NoError(t, err)
			}

			actor := ctx
			if tt.foreign {
				actor = authContext(t.Context(), createUser(t, pool))
			}
			res, err := store.NewItemBulkStore(db.New(pool)).BulkUpdateItems(actor, tt.input(ids))
			require.NoError(t, err)
			assert.Equal(t, tt.want, res.Count)
			if tt.archive != nil {
				assert.ElementsMatch(t, tt.archive(ids), res.ArchivedIDs)
			} else {
				assert.Empty(t, res.ArchivedIDs)
			}

			var got []service.Item
			for _, id := range ids {
				item, err := items.GetItem(ctx, id)
				if tt.input(ids).Action == service.BulkDelete && !tt.foreign {
					require.ErrorIs(t, err, service.ErrItemNotFound)
					continue
				}
				require.NoError(t, err)
				got = append(got, item)
			}
			if tt.foreign {
				assert.Len(t, got, 2)
			}
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}
