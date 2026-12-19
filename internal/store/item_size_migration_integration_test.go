package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
)

func TestIntegrationItemSizeMigration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		category   string
		size       *string
		wantSystem *string
		wantValue  *string
		wantDown   *string
	}{
		{name: "uk shoe", category: "Shoes", size: strPtr("UK 9"), wantSystem: strPtr("uk"), wantValue: strPtr("9"), wantDown: strPtr("UK 9")},
		{name: "compact uk shoe", category: "Shoes", size: strPtr("uk9"), wantSystem: strPtr("uk"), wantValue: strPtr("9"), wantDown: strPtr("UK 9")},
		{name: "trailing system", category: "Shoes", size: strPtr("10 UK"), wantSystem: strPtr("other"), wantValue: strPtr("10 UK"), wantDown: strPtr("10 UK")},
		{name: "trailing eu", category: "Shoes", size: strPtr("42.5 EU"), wantSystem: strPtr("other"), wantValue: strPtr("42.5 EU"), wantDown: strPtr("42.5 EU")},
		{name: "eu shoe", category: "Shoes", size: strPtr("EU 42.5"), wantSystem: strPtr("eu"), wantValue: strPtr("42.5"), wantDown: strPtr("EU 42.5")},
		{name: "cm shoe", category: "Shoes", size: strPtr("26.5cm"), wantSystem: strPtr("cm"), wantValue: strPtr("26.5"), wantDown: strPtr("26.5 cm")},
		{name: "bare shoe number", category: "Shoes", size: strPtr("9"), wantSystem: strPtr("other"), wantValue: strPtr("9"), wantDown: strPtr("9")},
		{name: "out of range shoe", category: "Shoes", size: strPtr("UK 40"), wantSystem: strPtr("other"), wantValue: strPtr("UK 40"), wantDown: strPtr("UK 40")},
		{name: "padded letter", category: "Tops", size: strPtr(" m "), wantSystem: strPtr("letter"), wantValue: strPtr("M"), wantDown: strPtr("M")},
		{name: "word size", category: "Tops", size: strPtr("Large"), wantSystem: strPtr("other"), wantValue: strPtr("Large"), wantDown: strPtr("Large")},
		{name: "waist leg on tops", category: "Tops", size: strPtr("32x34"), wantSystem: strPtr("other"), wantValue: strPtr("32x34"), wantDown: strPtr("32x34")},
		{name: "waist leg slash", category: "Bottoms", size: strPtr("32/32"), wantSystem: strPtr("waist_leg"), wantValue: strPtr("32/32"), wantDown: strPtr("32/32")},
		{name: "waist leg compact l", category: "Bottoms", size: strPtr("W32L32"), wantSystem: strPtr("waist_leg"), wantValue: strPtr("32/32"), wantDown: strPtr("32/32")},
		{name: "waist leg x", category: "Bottoms", size: strPtr("32 x 34"), wantSystem: strPtr("waist_leg"), wantValue: strPtr("32/34"), wantDown: strPtr("32/34")},
		{name: "letter on bottoms", category: "Bottoms", size: strPtr("M"), wantSystem: strPtr("letter"), wantValue: strPtr("M"), wantDown: strPtr("M")},
		{name: "tailored", category: "Outerwear", size: strPtr("38R"), wantSystem: strPtr("uk_tailored"), wantValue: strPtr("38R"), wantDown: strPtr("UK 38R")},
		{name: "tailored with space", category: "Outerwear", size: strPtr("38 R"), wantSystem: strPtr("uk_tailored"), wantValue: strPtr("38R"), wantDown: strPtr("UK 38R")},
		{name: "tailored 48", category: "Outerwear", size: strPtr("48R"), wantSystem: strPtr("uk_tailored"), wantValue: strPtr("48R"), wantDown: strPtr("UK 48R")},
		{name: "one size", category: "Accessories", size: strPtr("One Size"), wantSystem: strPtr("one_size"), wantValue: strPtr("One size"), wantDown: strPtr("One size")},
		{name: "long legacy text", category: "Tops", size: strPtr("Medium (fits like a large)"), wantSystem: strPtr("other"), wantValue: strPtr("Medium (fits like a large)"), wantDown: strPtr("Medium (fits like a large)")},
		{name: "other needs trim", category: "Tops", size: strPtr("  Petite 8  "), wantSystem: strPtr("other"), wantValue: strPtr("Petite 8"), wantDown: strPtr("Petite 8")},
		{name: "huge digit run", category: "Tops", size: strPtr("UK 99999999999"), wantSystem: strPtr("other"), wantValue: strPtr("UK 99999999999"), wantDown: strPtr("UK 99999999999")},
		{name: "empty string", category: "Tops", size: strPtr("")},
		{name: "null", category: "Tops"},
	}

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261214000001)
	userID := createUser(t, pool)

	ids := make([]uuid.UUID, len(tests))
	for i, tt := range tests {
		ids[i] = uuid.Must(uuid.NewV7())
		_, err := pool.Exec(t.Context(),
			`INSERT INTO items (id, user_id, name, category, size) VALUES ($1, $2, $3, $4, $5)`,
			ids[i], userID, tt.name, tt.category, tt.size)
		require.NoError(t, err, tt.name)
	}

	gothreadstest.MigrateUpTo(t, pool, 20261216000001)
	for i, tt := range tests {
		t.Run("up "+tt.name, func(t *testing.T) {
			var system, value *string
			require.NoError(t, pool.QueryRow(t.Context(),
				`SELECT size_system, size_value FROM items WHERE id = $1`, ids[i]).Scan(&system, &value))
			assert.Equal(t, tt.wantSystem, system)
			assert.Equal(t, tt.wantValue, value)
		})
	}

	gothreadstest.MigrateDownTo(t, pool, 20261214000001)
	for i, tt := range tests {
		t.Run("down "+tt.name, func(t *testing.T) {
			var size *string
			require.NoError(t, pool.QueryRow(t.Context(), `SELECT size FROM items WHERE id = $1`, ids[i]).Scan(&size))
			assert.Equal(t, tt.wantDown, size)
		})
	}
}

func TestIntegrationItemSizeRoundTrip(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	want := service.ItemSize{
		Main:    &service.Size{System: service.SizeUK, Value: "9"},
		Extra:   []service.Size{{System: service.SizeEU, Value: "43"}, {System: service.SizeUS, Value: "10"}},
		Fit:     service.FitSmall,
		FitNote: "Tight across the toes",
	}
	created, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Boots", Category: "Shoes", Size: want})
	require.NoError(t, err)

	got, err := env.items.GetItem(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got.Size)

	plain, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	got, err = env.items.GetItem(ctx, plain.ID)
	require.NoError(t, err)
	assert.Equal(t, service.ItemSize{}, got.Size)
}

func strPtr(s string) *string { return &s }
