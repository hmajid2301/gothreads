package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
)

func TestIntegrationItemStore_SetItemArchivedDetails(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	items := gothreadstest.NewItemService(pool)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	acquired := time.Now().UTC().AddDate(0, -6, 0).Truncate(24 * time.Hour)
	item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Coat", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Coat", Category: "Outerwear", AcquiredOn: &acquired})
	require.NoError(t, err)
	leftOn := time.Now().UTC().AddDate(0, 0, -3).Truncate(24 * time.Hour)

	got, err := items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: item.ID, Archived: true, Note: "Vinted", Details: service.ArchiveDetails{
		Destination: "sold", Why: "doesnt_fit", Amount: &service.Money{Minor: 3500, Currency: "GBP"}, LeftOn: &leftOn,
	}})
	require.NoError(t, err)
	assert.Equal(t, "sold", got.Archive.Destination)
	assert.Equal(t, "doesnt_fit", got.Archive.Why)
	assert.Equal(t, &service.Money{Minor: 3500, Currency: "GBP"}, got.Archive.Amount)
	require.NotNil(t, got.Archive.LeftOn)
	assert.Equal(t, leftOn.Format(time.DateOnly), got.Archive.LeftOn.Format(time.DateOnly))

	got, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: item.ID, Archived: true, Details: service.ArchiveDetails{Destination: "donated", LeftOn: &leftOn}})
	require.NoError(t, err)
	assert.Equal(t, service.ArchiveDetails{Destination: "donated", LeftOn: got.Archive.LeftOn}, got.Archive)
	assert.Empty(t, got.ArchivedNote)

	_, err = items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Coat", Category: "Outerwear", AcquiredOn: new(leftOn.AddDate(0, 0, 1))})
	require.ErrorIs(t, err, service.ErrAcquiredAfterLeftOn)

	got, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: item.ID})
	require.NoError(t, err)
	assert.False(t, got.Archived)
	assert.Equal(t, service.ArchiveDetails{}, got.Archive)
	var dest, why, currency *string
	var amount *int64
	var left *time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT archive_destination, archive_why, archive_amount_minor, archive_currency, left_on FROM items WHERE id = $1`, item.ID).
		Scan(&dest, &why, &amount, &currency, &left))
	assert.Nil(t, dest)
	assert.Nil(t, why)
	assert.Nil(t, amount)
	assert.Nil(t, currency)
	assert.Nil(t, left)
}

func TestIntegrationSearchItems_Destination(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	items := gothreadstest.NewItemService(pool)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	archive := func(name, category string, details service.ArchiveDetails) uuid.UUID {
		t.Helper()
		item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: name, Category: category})
		require.NoError(t, err)
		_, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: item.ID, Archived: true, Details: details})
		require.NoError(t, err)
		return item.ID
	}
	soldTee := archive("Sold tee", "Tops", service.ArchiveDetails{Destination: "sold"})
	soldBoots := archive("Sold boots", "Shoes", service.ArchiveDetails{Destination: "sold"})
	whyOnly := archive("Why only", "Tops", service.ArchiveDetails{Why: "worn_out"})
	bare := archive("Bare", "Tops", service.ArchiveDetails{})
	archive("Donated", "Tops", service.ArchiveDetails{Destination: "donated"})
	_, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Active", Category: "Tops"})
	require.NoError(t, err)

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []uuid.UUID
	}{
		{name: "sold", filter: service.ItemFilter{Archived: true, Destination: "sold"}, want: []uuid.UUID{soldTee, soldBoots}},
		{name: "none includes why only", filter: service.ItemFilter{Archived: true, Destination: "none"}, want: []uuid.UUID{whyOnly, bare}},
		{name: "combined with category", filter: service.ItemFilter{Archived: true, Destination: "sold", Category: "Shoes"}, want: []uuid.UUID{soldBoots}},
		{name: "ignored on active search", filter: service.ItemFilter{Destination: "sold", Category: "Tops"}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := items.SearchItems(ctx, tt.filter)

			require.NoError(t, err)
			var ids []uuid.UUID
			for _, it := range got {
				if it.Name != "Active" {
					ids = append(ids, it.ID)
				}
			}
			assert.ElementsMatch(t, tt.want, ids)
		})
	}
}

func TestIntegrationCountArchivedByDestination(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	items := gothreadstest.NewItemService(pool)
	owner, other := createUser(t, pool), createUser(t, pool)
	ctx, otherCtx := authContext(t.Context(), owner), authContext(t.Context(), other)
	for _, tc := range []struct {
		user uuid.UUID
		dest string
	}{{user: owner, dest: "sold"}, {user: owner, dest: "sold"}, {user: owner}, {user: other, dest: "lost"}} {
		c := ctx
		if tc.user == other {
			c = otherCtx
		}
		item, err := items.CreateItem(c, tc.user, service.CreateItemInput{Name: "Item", Category: "Tops"})
		require.NoError(t, err)
		_, err = items.SetItemArchived(c, service.SetItemArchivedInput{ItemID: item.ID, Archived: true, Details: service.ArchiveDetails{Destination: tc.dest}})
		require.NoError(t, err)
	}
	_, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Active", Category: "Tops"})
	require.NoError(t, err)

	got, err := items.CountArchivedByDestination(ctx)

	require.NoError(t, err)
	assert.Equal(t, map[string]int{"sold": 2, "none": 1}, got)
}
