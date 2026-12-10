package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationSettingsStore_Location(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Nil(t, got.Location, "no row yet")
	assert.Equal(t, ownerID.String()+"@test.com", got.AccountEmail)

	london := service.Location{Name: "London, England, United Kingdom", Latitude: 51.50853, Longitude: -0.12574}
	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, &london))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	require.NotNil(t, got.Location)
	assert.Equal(t, london, *got.Location)

	paris := service.Location{Name: "Paris, Île-de-France, France", Latitude: 48.85341, Longitude: 2.3488}
	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, &paris))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, paris, *got.Location, "upsert replaces")

	other, err := settings.GetSettings(otherCtx)
	require.NoError(t, err)
	assert.Nil(t, other.Location, "RLS hides other users' settings")

	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, nil))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Nil(t, got.Location)
}

func TestIntegrationSettingsStore_LaundryThreshold(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerCtx := authContext(t.Context(), createUser(t, pool))
	otherCtx := authContext(t.Context(), createUser(t, pool))

	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, 5, got.LaundryThreshold, "default")

	require.NoError(t, settings.SetLaundryThreshold(ownerCtx, 12))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, 12, got.LaundryThreshold)

	other, err := settings.GetSettings(otherCtx)
	require.NoError(t, err)
	assert.Equal(t, 5, other.LaundryThreshold, "only the current user is updated")

	require.Error(t, settings.SetLaundryThreshold(ownerCtx, 0), "CHECK constraint")
	require.ErrorIs(t, settings.SetLaundryThreshold(t.Context(), 7), service.ErrNotFound, "no current user")
}
