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

func TestIntegrationSizesStore_Measurements(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	sizes := store.NewSizesStore(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	require.NoError(t, sizes.SetMeasurements(ctx, userID, map[service.MeasurementKind]int{service.MeasureHeight: 1778, service.MeasureWeight: 72500}))
	got, err := sizes.ListMeasurements(ctx)
	require.NoError(t, err)
	require.Len(t, got, 2)
	for _, m := range got {
		assert.False(t, m.UpdatedAt.IsZero())
	}

	require.NoError(t, sizes.SetMeasurements(ctx, userID, map[service.MeasurementKind]int{service.MeasureHeight: 0}))
	got, err = sizes.ListMeasurements(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, service.MeasureWeight, got[0].Kind)
	assert.Equal(t, 72500, got[0].Value)

	other, err := sizes.ListMeasurements(otherCtx)
	require.NoError(t, err)
	assert.Empty(t, other)
}

func TestIntegrationSizesStore_MeasurementsUnchangedKeepsUpdatedAt(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	sizes := store.NewSizesStore(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	require.NoError(t, sizes.SetMeasurements(ctx, userID, map[service.MeasurementKind]int{service.MeasureHeight: 1778}))
	_, err := pool.Exec(t.Context(), `UPDATE body_measurements SET updated_at = '2020-01-01T00:00:00Z'`)
	require.NoError(t, err)
	before, err := sizes.ListMeasurements(ctx)
	require.NoError(t, err)

	require.NoError(t, sizes.SetMeasurements(ctx, userID, map[service.MeasurementKind]int{service.MeasureHeight: 1778}))
	same, err := sizes.ListMeasurements(ctx)
	require.NoError(t, err)
	assert.Equal(t, before[0].UpdatedAt, same[0].UpdatedAt)

	require.NoError(t, sizes.SetMeasurements(ctx, userID, map[service.MeasurementKind]int{service.MeasureHeight: 1800}))
	changed, err := sizes.ListMeasurements(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1800, changed[0].Value)
	assert.True(t, changed[0].UpdatedAt.After(before[0].UpdatedAt))
}

func TestIntegrationSizesStore_MySizes(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	sizes := store.NewSizesStore(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	otherID := createUser(t, pool)
	otherCtx := authContext(t.Context(), otherID)

	first, err := sizes.UpsertMySize(ctx, userID, service.MySize{Category: "Shoes", Brand: "Nike", Size: service.Size{System: service.SizeUK, Value: "9"}})
	require.NoError(t, err)
	second, err := sizes.UpsertMySize(ctx, userID, service.MySize{Category: "Shoes", Brand: "nike", Size: service.Size{System: service.SizeUK, Value: "9.5"}})
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)

	got, err := sizes.ListMySizes(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "9.5", got[0].Size.Value)
	assert.Equal(t, "nike", got[0].Brand)

	other, err := sizes.ListMySizes(otherCtx)
	require.NoError(t, err)
	assert.Empty(t, other)
	require.ErrorIs(t, sizes.DeleteMySize(otherCtx, first.ID), service.ErrNotFound)

	require.NoError(t, sizes.DeleteMySize(ctx, first.ID))
	require.ErrorIs(t, sizes.DeleteMySize(ctx, first.ID), service.ErrNotFound)
}

func TestIntegrationSizesStore_ListOwnedSizes(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	sizes := store.NewSizesStore(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	uk9 := &service.Size{System: service.SizeUK, Value: "9"}

	create := func(brand string, fit service.Fit, draft bool) service.Item {
		item, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{
			Name: "Boots", Category: "Shoes", Brand: brand, IsDraft: draft,
			Size: service.ItemSize{Main: uk9, Fit: fit},
		})
		require.NoError(t, err)
		return item
	}
	create("Nike", service.FitLarge, false)
	create("nike", service.FitSmall, false)
	create("Nike", "", true)
	archived := create("Nike", "", false)
	_, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops", Brand: "Nike"})
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), "UPDATE items SET archived_at = now(), left_on = CURRENT_DATE WHERE id = $1", archived.ID)
	require.NoError(t, err)

	got, err := sizes.ListOwnedSizes(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Shoes", got[0].Category)
	assert.Equal(t, "Nike", got[0].Brand)
	assert.Equal(t, *uk9, got[0].Size)
	assert.Equal(t, 2, got[0].Count)
	assert.Equal(t, 1, got[0].RunsSmall)
	assert.Equal(t, 1, got[0].RunsLarge)

	other, err := sizes.ListOwnedSizes(authContext(t.Context(), createUser(t, env.pool)))
	require.NoError(t, err)
	assert.Empty(t, other)
}

func TestIntegrationSettingsStore_Units(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	settings := store.NewSettingsStore(db.New(pool))
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	got, err := settings.GetSettings(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.UnitsMetric, got.Units)

	require.NoError(t, settings.SetUnits(ctx, userID, service.UnitsImperial))
	got, err = settings.GetSettings(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.UnitsImperial, got.Units)
}
