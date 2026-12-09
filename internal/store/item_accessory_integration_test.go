package store_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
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
		{name: "accessory with type and material", input: service.UpdateItemInput{Name: "Watch", Category: "Accessories", AccessoryType: "Watch", Material: "Steel"}},
		{name: "material on any category", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", Material: "60% cotton, 40% linen"}},
		{name: "type outside accessories rejected", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", AccessoryType: "Bag"}, wantErr: true},
		{name: "unknown type rejected", input: service.UpdateItemInput{Name: "Brooch", Category: "Accessories", AccessoryType: "Brooch"}, wantErr: true},
		{name: "material over 100 chars rejected", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", Material: strings.Repeat("x", 101)}, wantErr: true},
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
			assert.Equal(t, tt.input.Material, got.Material)

			fetched, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.input.Material, fetched.Material)
		})
	}
}
