package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

func TestIntegrationItemArchiveReasonsMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261223000004)
	userID := createUser(t, pool)
	archivedID, activeID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	archivedAt := time.Date(2026, 11, 2, 23, 30, 0, 0, time.UTC)
	_, err := pool.Exec(t.Context(), `INSERT INTO items (id, user_id, name, category, archived_at) VALUES ($1, $2, 'Old', 'Tops', $3), ($4, $2, 'New', 'Tops', NULL)`,
		archivedID, userID, archivedAt, activeID)
	require.NoError(t, err)

	gothreadstest.MigrateUpTo(t, pool, 20261224000002)

	var archivedLeft, activeLeft *time.Time
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT left_on FROM items WHERE id = $1`, archivedID).Scan(&archivedLeft))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT left_on FROM items WHERE id = $1`, activeID).Scan(&activeLeft))
	require.NotNil(t, archivedLeft)
	assert.Equal(t, "2026-11-02", archivedLeft.Format(time.DateOnly))
	assert.Nil(t, activeLeft)

	tests := []struct {
		name       string
		sql        string
		constraint string
	}{
		{name: "amount without currency", sql: `UPDATE items SET archive_destination = 'sold', archive_amount_minor = 100 WHERE id = $1`, constraint: "items_archive_amount_pair"},
		{name: "amount on donated", sql: `UPDATE items SET archive_destination = 'donated', archive_amount_minor = 100, archive_currency = 'GBP' WHERE id = $1`, constraint: "items_archive_amount_destination"},
		{name: "archived without left on", sql: `UPDATE items SET left_on = NULL WHERE id = $1`, constraint: "items_left_on_archived"},
		{name: "details on an active item", sql: `UPDATE items SET archived_at = NULL, left_on = NULL, archive_why = 'damaged' WHERE id = $1`, constraint: "items_archive_details_archived"},
		{name: "unknown destination", sql: `UPDATE items SET archive_destination = 'eaten' WHERE id = $1`, constraint: "items_archive_destination_check"},
		{name: "lowercase currency", sql: `UPDATE items SET archive_destination = 'sold', archive_amount_minor = 100, archive_currency = 'gbp' WHERE id = $1`, constraint: "items_archive_currency_check"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(t.Context(), tt.sql, archivedID)

			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, tt.constraint, pgErr.ConstraintName)
		})
	}
}
