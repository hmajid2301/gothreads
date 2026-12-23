package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

func TestIntegrationCalendarEntriesMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261221000005)
	ctx := t.Context()
	worn := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	planned := worn.AddDate(0, 0, 1)

	type seeded struct{ user, outfit, item, occasion uuid.UUID }
	seed := func(name string) seeded {
		s := seeded{user: createUser(t, pool), outfit: uuid.Must(uuid.NewV7()), item: uuid.Must(uuid.NewV7()), occasion: uuid.Must(uuid.NewV7())}
		_, err := pool.Exec(ctx, `INSERT INTO items (id, user_id, name, category) VALUES ($1, $2, $3, 'Tops')`, s.item, s.user, name)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO outfits (id, user_id, name) VALUES ($1, $2, $3)`, s.outfit, s.user, name)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO occasions (id, user_id, name) VALUES ($1, $2, $3)`, s.occasion, s.user, name)
		require.NoError(t, err)
		for _, day := range []struct {
			on     time.Time
			status string
		}{{worn, "worn"}, {planned, "planned"}} {
			_, err = pool.Exec(ctx, `INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, $4)`, s.user, day.on, s.outfit, day.status)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO outfit_day_items (user_id, worn_on, item_id) VALUES ($1, $2, $3)`, s.user, day.on, s.item)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO outfit_day_occasions (user_id, worn_on, occasion_id) VALUES ($1, $2, $3)`, s.user, day.on, s.occasion)
			require.NoError(t, err)
		}
		for _, source := range []string{"calendar", "manual"} {
			_, err = pool.Exec(ctx, `INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, $3, $4)`, s.user, s.item, worn, source)
			require.NoError(t, err)
		}
		return s
	}
	users := []seeded{seed("Alice"), seed("Bob")}

	gothreadstest.MigrateUpTo(t, pool, 20261221000006)

	for _, u := range users {
		entries := map[time.Time]uuid.UUID{}
		rows, err := pool.Query(ctx, `SELECT worn_on, id FROM outfit_days WHERE user_id = $1`, u.user)
		require.NoError(t, err)
		for rows.Next() {
			var on time.Time
			var id uuid.UUID
			require.NoError(t, rows.Scan(&on, &id))
			entries[on.UTC()] = id
		}
		require.NoError(t, rows.Err())
		require.Len(t, entries, 2)

		for _, on := range []time.Time{worn, planned} {
			var items, occasions []uuid.UUID
			require.NoError(t, pool.QueryRow(ctx, `SELECT coalesce(array_agg(item_id), '{}') FROM outfit_day_items WHERE user_id = $1 AND entry_id = $2`, u.user, entries[on]).Scan(&items))
			require.NoError(t, pool.QueryRow(ctx, `SELECT coalesce(array_agg(occasion_id), '{}') FROM outfit_day_occasions WHERE user_id = $1 AND entry_id = $2`, u.user, entries[on]).Scan(&occasions))
			assert.Equal(t, []uuid.UUID{u.item}, items, "swap stays on its own entry")
			assert.Equal(t, []uuid.UUID{u.occasion}, occasions, "occasion stays on its own entry")
		}

		var calendarEntry, manualEntry *uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `SELECT calendar_entry_id FROM wear_history WHERE user_id = $1 AND source = 'calendar'`, u.user).Scan(&calendarEntry))
		require.NoError(t, pool.QueryRow(ctx, `SELECT calendar_entry_id FROM wear_history WHERE user_id = $1 AND source = 'manual'`, u.user).Scan(&manualEntry))
		require.NotNil(t, calendarEntry)
		assert.Equal(t, entries[worn], *calendarEntry, "calendar wear links to the worn entry")
		assert.Nil(t, manualEntry, "manual wear has no calendar entry")
	}

	gothreadstest.MigrateDownTo(t, pool, 20261221000005)
	for _, u := range users {
		var swaps, occasions int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outfit_day_items WHERE user_id = $1 AND worn_on IN ($2, $3)`, u.user, worn, planned).Scan(&swaps))
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outfit_day_occasions WHERE user_id = $1 AND worn_on IN ($2, $3)`, u.user, worn, planned).Scan(&occasions))
		assert.Equal(t, 2, swaps, "down migration keeps swaps on their dates")
		assert.Equal(t, 2, occasions, "down migration keeps occasions on their dates")
	}
}
