package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service/colours"
)

func TestIntegrationItemColorSwatchMigration(t *testing.T) {
	t.Parallel()

	texts := []string{
		"Black", "  NAVY  ", "Navy blue", "Dark blue", "Sky blue", "light-blue", "Blue", "Indigo denim",
		"Off white", "Ecru", "Stone", "Camel", "Charcoal", "Heather gray", "Olive", "Maroon", "Rust",
		"Mustard", "Lilac", "Blush", "Scarlet", "Blue/white", "White and blue", "Navy & white Breton stripe",
		"Striped", "Black watch tartan", "Floral print", "Multicolour", "Redwood", "Bluebell", "Unknown", "",
	}

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261221000007)
	userID := createUser(t, pool)

	ids := make([]uuid.UUID, len(texts))
	for i, text := range texts {
		ids[i] = uuid.Must(uuid.NewV7())
		_, err := pool.Exec(t.Context(),
			`INSERT INTO items (id, user_id, name, category, color) VALUES ($1, $2, 'Item', 'Tops', $3)`,
			ids[i], userID, text)
		require.NoError(t, err, text)
	}
	nullID := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(), `INSERT INTO items (id, user_id, name, category) VALUES ($1, $2, 'No colour', 'Tops')`, nullID, userID)
	require.NoError(t, err)

	gothreadstest.MigrateUpTo(t, pool, 20261222000003)

	for i, text := range texts {
		t.Run(text, func(t *testing.T) {
			var got *string
			require.NoError(t, pool.QueryRow(t.Context(), `SELECT color_swatch FROM items WHERE id = $1`, ids[i]).Scan(&got))

			if want := colours.Match(text); want == "" {
				assert.Nil(t, got)
			} else {
				require.NotNil(t, got)
				assert.Equal(t, want, *got)
			}
		})
	}

	var got *string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT color_swatch FROM items WHERE id = $1`, nullID).Scan(&got))
	assert.Nil(t, got)
}
