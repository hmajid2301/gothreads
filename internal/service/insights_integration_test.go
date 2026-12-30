package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationInsightsPage(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	owner := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, 'Owner', $2, 'test')`, owner, owner.String())
	require.NoError(t, err)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	today := time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC)
	items := service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool)})
	wears := store.NewWearStore(pool)
	repairs := store.NewRepairStore(pool)

	seed := func(name string, price, repair int64, worn int) service.Item {
		t.Helper()

		it, err := items.CreateItem(ctx, owner, service.CreateItemInput{
			Name: name, Category: "Outerwear", Brand: "Barbour", Price: &service.Money{Minor: price, Currency: "GBP"},
			Materials: []service.Material{{Name: "waxed cotton"}, {Name: "Wool", Part: "lining"}},
		})
		require.NoError(t, err)
		_, err = repairs.CreateRepair(ctx, service.RepairWrite{ItemID: it.ID, Kind: "repair", Description: "Fix", Cost: &service.Money{Minor: repair, Currency: "GBP"}, DoneOn: &today})
		require.NoError(t, err)
		for i := range worn {
			_, err := wears.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: it.ID, WornOn: today.AddDate(0, 0, -i-1), Source: service.WearSourceManual})
			require.NoError(t, err)
		}
		return it
	}
	jacket := seed("Jacket", 8000, 2500, 10)
	seed("Boots", 6000, 1000, 4)
	_, err = pool.Exec(ctx, `UPDATE items SET archived_at = now(), left_on = $2, archive_destination = 'sold', archive_amount_minor = 3000, archive_currency = 'GBP' WHERE id = $1`, jacket.ID, today.AddDate(0, 0, -1))
	require.NoError(t, err)

	outfits := mocks.NewMockInsightsOutfits(t)
	outfits.EXPECT().ListAllOutfits(mock.Anything).Return(nil, nil)
	svc := service.NewInsightsService(service.NewInsightsServiceInput{
		Store: wears, Items: items, Archived: items, Outfits: outfits, Costs: items, Repairs: service.NewRepairService(service.NewRepairServiceInput{Store: repairs}),
		Now: func() time.Time { return today.Add(12 * time.Hour) },
	})

	got, err := svc.Page(ctx, service.InsightsRange30d)
	require.NoError(t, err)

	require.Len(t, got.CostPerWear, 1)
	assert.Equal(t, "Boots", got.CostPerWear[0].Item.Name)
	assert.Equal(t, service.Money{Minor: 1750, Currency: "GBP"}, got.CostPerWear[0].Cost)
	require.NotNil(t, got.Money)
	assert.Equal(t, service.Money{Minor: 17500, Currency: "GBP"}, got.Money.Spent, "spent includes the archived jacket and both repairs")
	assert.Equal(t, service.Money{Minor: 3000, Currency: "GBP"}, got.Money.Recovered)
	require.NotNil(t, got.Leaving)
	require.Len(t, got.Leaving.Recent, 1)
	require.NotNil(t, got.Leaving.Recent[0].Net)
	assert.Equal(t, service.Money{Minor: 7500, Currency: "GBP"}, got.Leaving.Recent[0].Net.Net)
	require.NotNil(t, got.Leaving.Recent[0].PerWear)
	assert.Equal(t, service.Money{Minor: 750, Currency: "GBP"}, *got.Leaving.Recent[0].PerWear)
	assert.Equal(t, []service.BrandCount{{Brand: "Barbour", Wears: 4, Pieces: 1}}, got.Brands.ByWears)
	assert.Equal(t, []service.MaterialShare{{Name: "Waxed cotton", Percent: 100}}, got.Materials)
	assert.Equal(t, 1, got.InOut.Left)
}
