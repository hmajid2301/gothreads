package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationItemQueryRoundTrip(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	owner := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, 'Owner', $2, 'test')`, owner, owner.String())
	require.NoError(t, err)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	items := service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool)})
	percent := 100
	acquired := time.Date(2025, 3, 14, 0, 0, 0, 0, time.UTC)
	for _, input := range []service.CreateItemInput{
		{Name: "Wool coat", Category: "Outerwear", Price: &service.Money{Minor: 12500, Currency: "GBP"}, Materials: []service.Material{{Name: "Wool", Percent: &percent}}, AcquiredOn: &acquired},
		{Name: "Uncategorised draft", IsDraft: true},
	} {
		t.Run(input.Name, func(t *testing.T) {
			created, err := items.CreateItem(ctx, owner, input)
			require.NoError(t, err)
			loaded, err := items.GetItem(ctx, created.ID)
			require.NoError(t, err)
			for _, got := range []service.Item{created, loaded} {
				require.Equal(t, owner, got.UserID)
				require.Equal(t, input.Category, got.Category)
				require.Equal(t, input.IsDraft, got.IsDraft)
				require.Equal(t, input.Price, got.Price)
				require.Equal(t, input.Materials, got.Materials)
				require.Equal(t, input.AcquiredOn, got.AcquiredOn)
			}
		})
	}
}
