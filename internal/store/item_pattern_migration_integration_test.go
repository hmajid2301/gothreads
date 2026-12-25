package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

func TestIntegrationItemPatternMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261225000001)
	userID := createUser(t, pool)

	insert := func(id uuid.UUID, name, color string) {
		t.Helper()
		_, err := pool.Exec(t.Context(),
			`INSERT INTO items (id, user_id, name, category, color) VALUES ($1, $2, $3, 'Tops', $4)`,
			id, userID, name, color)
		require.NoError(t, err)
	}

	tartan := uuid.Must(uuid.NewV7())
	striped := uuid.Must(uuid.NewV7())
	solid := uuid.Must(uuid.NewV7())
	insert(tartan, "Suit", "navy tartan")
	insert(striped, "Breton Striped Tee", "")
	insert(solid, "Plain Tee", "navy")

	gothreadstest.MigrateUpTo(t, pool, 20261225000002)

	patternOf := func(id uuid.UUID) *string {
		t.Helper()
		var got *string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT pattern FROM items WHERE id = $1`, id).Scan(&got))
		return got
	}

	assert.Equal(t, "check", *patternOf(tartan))
	assert.Equal(t, "stripes", *patternOf(striped))
	assert.Nil(t, patternOf(solid))

	_, err := pool.Exec(t.Context(), `INSERT INTO items (user_id, name, category, pattern) VALUES ($1, 'Bad', 'Tops', 'spotted')`, userID)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, "items_pattern_check", pgErr.ConstraintName)

	_, err = pool.Exec(t.Context(), `INSERT INTO items (user_id, name, category, pattern) VALUES ($1, 'Plaid', 'Tops', 'check')`, userID)
	require.NoError(t, err)

	gothreadstest.MigrateDownTo(t, pool, 20261225000001)

	var column string
	err = pool.QueryRow(t.Context(), `SELECT column_name FROM information_schema.columns WHERE table_name = 'items' AND column_name = 'pattern'`).Scan(&column)
	assert.Error(t, err)
}
