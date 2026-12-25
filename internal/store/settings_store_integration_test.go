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

func TestIntegrationSettingsStore_LocationTimezone(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	tz, err := settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Empty(t, tz, "no row yet")

	auckland := service.Location{Name: "Auckland, New Zealand", Latitude: -36.84853, Longitude: 174.76349, Timezone: "Pacific/Auckland"}
	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, &auckland))
	tz, err = settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, "Pacific/Auckland", tz)
	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, auckland, *got.Location)

	paris := service.Location{Name: "Paris, Île-de-France, France", Latitude: 48.85341, Longitude: 2.3488}
	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, &paris))
	tz, err = settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Empty(t, tz, "a location without a zone clears the old one")

	require.NoError(t, settings.FillLocationTimezone(ownerCtx, auckland))
	tz, err = settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Empty(t, tz, "a forecast for a previous location does not fill")

	paris.Timezone = "Europe/Paris"
	require.NoError(t, settings.FillLocationTimezone(otherCtx, paris))
	tz, err = settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Empty(t, tz, "RLS stops another user filling it")

	require.NoError(t, settings.FillLocationTimezone(ownerCtx, paris))
	tz, err = settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, "Europe/Paris", tz)

	paris.Timezone = "Europe/Madrid"
	require.NoError(t, settings.FillLocationTimezone(ownerCtx, paris))
	tz, err = settings.LocationTimezone(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, "Europe/Paris", tz, "a stored zone is never overwritten")
}

func TestIntegrationSettingsStore_LaundryThresholds(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerCtx := authContext(t.Context(), createUser(t, pool))
	otherCtx := authContext(t.Context(), createUser(t, pool))

	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, service.LaundryThresholds{Default: 5, ByCategory: map[string]int{}}, got.Laundry, "defaults")

	saved := service.LaundryThresholds{Default: 12, ByCategory: map[string]int{"Bottoms": 10, "Outerwear": 20}}
	require.NoError(t, settings.SetLaundryThresholds(ownerCtx, saved))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, saved, got.Laundry)

	replaced := service.LaundryThresholds{Default: 4, ByCategory: map[string]int{"Bottoms": 8, "Shoes": 25}}
	require.NoError(t, settings.SetLaundryThresholds(ownerCtx, replaced))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, replaced, got.Laundry, "updates, adds and drops overrides")

	require.NoError(t, settings.SetLaundryThresholds(ownerCtx, service.LaundryThresholds{Default: 4}))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Empty(t, got.Laundry.ByCategory, "clearing every override")

	other, err := settings.GetSettings(otherCtx)
	require.NoError(t, err)
	assert.Equal(t, service.LaundryThresholds{Default: 5, ByCategory: map[string]int{}}, other.Laundry, "only the current user is updated")

	require.Error(t, settings.SetLaundryThresholds(ownerCtx, service.LaundryThresholds{Default: 0}), "CHECK on default")
	require.Error(t, settings.SetLaundryThresholds(ownerCtx, service.LaundryThresholds{Default: 3, ByCategory: map[string]int{"Tops": -1}}), "CHECK on override")

	neverWash := service.LaundryThresholds{Default: 4, ByCategory: map[string]int{"Accessories": 0}}
	require.NoError(t, settings.SetLaundryThresholds(ownerCtx, neverWash), "zero override means never wash")
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, neverWash, got.Laundry)
	require.ErrorIs(t, settings.SetLaundryThresholds(t.Context(), service.LaundryThresholds{Default: 7}), service.ErrNotFound, "no current user")
}

func TestIntegrationSettingsStore_BuilderHideAccessories(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.True(t, got.BuilderHideAccessories, "no row defaults to hidden")

	london := service.Location{Name: "London", Latitude: 51.5, Longitude: -0.1}
	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, &london))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.True(t, got.BuilderHideAccessories, "location row defaults to hidden")

	require.NoError(t, settings.SetBuilderHideAccessories(ownerCtx, ownerID, false))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.False(t, got.BuilderHideAccessories)
	require.NotNil(t, got.Location, "keeps the location")
	assert.Equal(t, london, *got.Location)

	require.NoError(t, settings.SetBuilderHideAccessories(ownerCtx, ownerID, true))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.True(t, got.BuilderHideAccessories)

	require.NoError(t, settings.SetBuilderHideAccessories(ownerCtx, ownerID, false))
	other, err := settings.GetSettings(otherCtx)
	require.NoError(t, err)
	assert.True(t, other.BuilderHideAccessories, "only the current user is updated")
}

func TestIntegrationSettingsStore_HomeSentenceOpen(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	open, err := settings.HomeSentenceOpen(ownerCtx)
	require.NoError(t, err)
	assert.True(t, open, "no row defaults to open")

	london := service.Location{Name: "London", Latitude: 51.5, Longitude: -0.1}
	require.NoError(t, settings.SetLocation(ownerCtx, ownerID, &london))
	open, err = settings.HomeSentenceOpen(ownerCtx)
	require.NoError(t, err)
	assert.True(t, open, "location row defaults to open")

	require.NoError(t, settings.SetHomeSentenceOpen(ownerCtx, ownerID, false))
	open, err = settings.HomeSentenceOpen(ownerCtx)
	require.NoError(t, err)
	assert.False(t, open)
	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	require.NotNil(t, got.Location, "keeps the location")

	other, err := settings.HomeSentenceOpen(otherCtx)
	require.NoError(t, err)
	assert.True(t, other, "only the current user is updated")

	require.NoError(t, settings.SetHomeSentenceOpen(ownerCtx, ownerID, true))
	open, err = settings.HomeSentenceOpen(ownerCtx)
	require.NoError(t, err)
	assert.True(t, open)
}

func TestIntegrationSettingsStore_MinFit(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	got, err := settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, service.FitWearable, got.MinFit, "no row defaults to wearable")

	require.NoError(t, settings.SetMinFit(ownerCtx, ownerID, service.FitWell))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, service.FitWell, got.MinFit)
	assert.True(t, got.BuilderHideAccessories, "other settings keep their defaults")

	require.NoError(t, settings.SetMinFit(ownerCtx, ownerID, service.FitNone))
	got, err = settings.GetSettings(ownerCtx)
	require.NoError(t, err)
	assert.Equal(t, service.FitNone, got.MinFit, "any fit")

	other, err := settings.GetSettings(otherCtx)
	require.NoError(t, err)
	assert.Equal(t, service.FitWearable, other.MinFit, "only the current user is updated")
}
