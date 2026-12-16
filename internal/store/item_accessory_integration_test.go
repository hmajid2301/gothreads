package store_test

import (
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationItemStore_AccessoryTypeAndMaterial(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)

	tests := []struct {
		name    string
		input   service.UpdateItemInput
		wantErr bool
	}{
		{name: "accessory with type and material", input: service.UpdateItemInput{Name: "Watch", Category: "Accessories", AccessoryType: "Watch", Materials: []service.Material{{Name: "Steel"}}}},
		{name: "materials with percentages on any category", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", Materials: []service.Material{{Name: "Cotton", Percent: intPtr(60)}, {Name: "Linen", Percent: intPtr(40)}}}},
		{name: "clearing materials", input: service.UpdateItemInput{Name: "Tee", Category: "Tops"}},
		{name: "unknown type rejected", input: service.UpdateItemInput{Name: "Brooch", Category: "Accessories", AccessoryType: "Brooch"}, wantErr: true},
		{name: "more than 10 materials rejected", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", Materials: elevenMaterials()}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.UpdateItem(ctx, item.ID, tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.input.AccessoryType, got.AccessoryType)
			assert.Equal(t, tt.input.Materials, got.Materials)

			fetched, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.input.Materials, fetched.Materials)
		})
	}

	t.Run("type outside accessories rejected", func(t *testing.T) {
		accessoryType := "Bag"
		_, err := db.New(env.pool).UpdateItem(ctx, db.UpdateItemParams{
			ID: item.ID, Name: "Tee", Category: "Tops", AccessoryType: &accessoryType, SizeExtra: []byte(`[]`),
			Materials: []byte(`[]`), Seasons: []string{},
		})
		var constraintErr *pgconn.PgError
		require.ErrorAs(t, err, &constraintErr)
		assert.Equal(t, "items_accessory_type_only_on_accessories", constraintErr.ConstraintName)
	})
}

func TestIntegrationItemStore_ListMaterialNames(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	for _, materials := range [][]service.Material{
		{{Name: "Bamboo", Percent: intPtr(60)}, {Name: "cotton", Percent: intPtr(40)}},
		{{Name: "Cotton"}},
	} {
		_, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops", Materials: materials})
		require.NoError(t, err)
	}
	_, err := env.items.CreateItem(authContext(t.Context(), otherID), otherID, service.CreateItemInput{
		Name: "Secret", Category: "Tops", Materials: []service.Material{{Name: "Vicuna"}},
	})
	require.NoError(t, err)

	got, err := db.New(env.pool).ListMaterialNames(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"Bamboo", "Cotton"}, got)
}

func TestIntegrationItemStore_CareAI(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	suede := []service.Material{{Name: "Suede"}}
	item, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Shoe", Category: "Shoes", Materials: suede})
	require.NoError(t, err)

	queries := db.New(env.pool)
	care := "Brush when dry\nAvoid rain"
	rows, err := queries.SetItemCareAI(ctx, db.SetItemCareAIParams{ID: item.ID, CareAi: &care})
	require.NoError(t, err)
	require.EqualValues(t, 1, rows)
	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, "Brush when dry\nAvoid rain", got.CareAI)

	tests := []struct {
		name      string
		materials []service.Material
		want      string
	}{
		{name: "other edits keep the tips", materials: suede, want: "Brush when dry\nAvoid rain"},
		{name: "changing materials clears the tips", materials: []service.Material{{Name: "Leather"}}, want: ""},
	}
	for _, tt := range tests {
		updated, err := env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Shoe v2", Category: "Shoes", Materials: tt.materials})
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, updated.CareAI, tt.name)
	}

	strangerID := createUser(t, env.pool)
	hijack := "hijack"
	rows, err = queries.SetItemCareAI(authContext(t.Context(), strangerID), db.SetItemCareAIParams{ID: item.ID, CareAi: &hijack})
	require.NoError(t, err)
	require.Zero(t, rows)
	rows, err = queries.SetItemCareAI(ctx, db.SetItemCareAIParams{ID: uuid.Must(uuid.NewV7()), CareAi: &care})
	require.NoError(t, err)
	require.Zero(t, rows)
}

func intPtr(n int) *int {
	return &n
}

func elevenMaterials() []service.Material {
	out := make([]service.Material, 11)
	for i := range out {
		out[i] = service.Material{Name: strings.Repeat("m", i+1)}
	}
	return out
}
