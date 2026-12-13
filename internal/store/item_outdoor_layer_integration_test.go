package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationItemStore_OutdoorLayer(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	tests := []struct {
		name   string
		create *bool
		update *bool
		want   *bool
	}{
		{name: "unset stays unset", create: nil, update: nil, want: nil},
		{name: "override true", create: nil, update: boolPtr(true), want: boolPtr(true)},
		{name: "override false", create: boolPtr(true), update: boolPtr(false), want: boolPtr(false)},
		{name: "reset to default", create: boolPtr(true), update: nil, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			created, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Parka", Category: "Outerwear", OutdoorLayer: tt.create})
			require.NoError(t, err)
			assert.Equal(t, tt.create, created.OutdoorLayer)

			updated, err := env.items.UpdateItem(ctx, created.ID, service.UpdateItemInput{Name: "Parka", Category: "Outerwear", OutdoorLayer: tt.update})
			require.NoError(t, err)
			assert.Equal(t, tt.want, updated.OutdoorLayer)

			fetched, err := env.items.GetItem(ctx, created.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, fetched.OutdoorLayer)
		})
	}
}

func boolPtr(b bool) *bool {
	return &b
}
