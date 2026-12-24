package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationWantSwatchFormalityMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	userID := createUser(t, pool)

	tests := []struct {
		name           string
		swatch         string
		formality      string
		wantConstraint string
	}{
		{name: "empty values", swatch: "", formality: ""},
		{name: "known values", swatch: "Light blue", formality: "smart_casual"},
		{name: "unknown swatch", swatch: "Teal", wantConstraint: "wants_swatch_check"},
		{name: "unknown formality", formality: "black_tie", wantConstraint: "wants_formality_check"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(t.Context(),
				`INSERT INTO wants (user_id, kind, name, swatch, formality) VALUES ($1, 'style', 'Want', $2, $3)`,
				userID, tt.swatch, tt.formality)

			if tt.wantConstraint == "" {
				require.NoError(t, err)
				return
			}
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, tt.wantConstraint, pgErr.ConstraintName)
		})
	}

	t.Run("defaults are empty", func(t *testing.T) {
		var swatch, formality string
		require.NoError(t, pool.QueryRow(t.Context(),
			`INSERT INTO wants (user_id, kind, name) VALUES ($1, 'style', 'Plain') RETURNING swatch, formality`, userID,
		).Scan(&swatch, &formality))

		assert.Empty(t, swatch)
		assert.Empty(t, formality)
	})
}

func TestIntegrationWantSwatchFormalityRoundTrip(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)

	created, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual"})
	require.NoError(t, err)
	assert.Equal(t, "Navy", created.Swatch)
	assert.Equal(t, "smart_casual", created.Formality)

	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: created.ID, Name: "Chinos", Category: "Bottoms", Swatch: "Beige", Formality: "smart"}))
	got, err := wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Beige", got.Swatch)
	assert.Equal(t, "smart", got.Formality)

	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: created.ID, Name: "Chinos"}))
	require.NoError(t, wants.FillWantDetails(ctx, service.FillWantDetailsInput{ID: created.ID, Swatch: "Navy"}))
	got, err = wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Navy", got.Swatch)
	assert.Empty(t, got.Formality)

	require.NoError(t, wants.FillWantDetails(ctx, service.FillWantDetailsInput{ID: created.ID, Swatch: "Black"}))
	got, err = wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Navy", got.Swatch, "fill never overwrites a chosen swatch")
}
