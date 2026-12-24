package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

func TestIntegrationItemFormalityMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	userID := createUser(t, pool)

	tests := []struct {
		name           string
		category       string
		outerwear      *string
		formality      *string
		wantConstraint string
	}{
		{name: "invalid formality", category: "Tops", formality: new("black_tie"), wantConstraint: "items_formality_check"},
		{name: "suit on outerwear", category: "Outerwear", outerwear: new("Suit"), formality: new("smart")},
		{name: "suit on tops", category: "Tops", outerwear: new("Suit"), wantConstraint: "items_outerwear_type_only_on_outerwear"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(t.Context(),
				`INSERT INTO items (user_id, name, category, outerwear_type, formality) VALUES ($1, 'Item', $2, $3, $4)`,
				userID, tt.category, tt.outerwear, tt.formality)

			if tt.wantConstraint == "" {
				require.NoError(t, err)
				return
			}
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, tt.wantConstraint, pgErr.ConstraintName)
		})
	}

	t.Run("down maps suit to other", func(t *testing.T) {
		gothreadstest.MigrateDownTo(t, pool, 20261224000002)

		var outerwear string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT outerwear_type FROM items WHERE user_id = $1 AND category = 'Outerwear'`, userID).Scan(&outerwear))
		assert.Equal(t, "Other", outerwear)
		_, err := pool.Exec(t.Context(), `INSERT INTO items (user_id, name, category, outerwear_type) VALUES ($1, 'Suit', 'Outerwear', 'Suit')`, userID)
		require.Error(t, err)
	})
}
