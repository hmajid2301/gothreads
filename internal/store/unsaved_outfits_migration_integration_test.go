package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

func TestIntegrationUnsavedOutfitsMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261230000100)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	var converted time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT tstamp AT TIME ZONE current_setting('TimeZone') FROM goose_db_version WHERE version_id = 20261230000100 AND is_applied`).Scan(&converted))
	user := createUser(t, pool)
	items := map[string]uuid.UUID{}
	for _, it := range []struct{ name, category, outerwear string }{
		{"Grey Tee", "Tops", ""}, {"Navy Chinos", "Bottoms", ""}, {"Chelsea Boots", "Shoes", ""}, {"Wool Coat", "Outerwear", "Coat"},
	} {
		id := uuid.Must(uuid.NewV7())
		items[it.name] = id
		exec(`INSERT INTO items (id, user_id, name, category, outerwear_type) VALUES ($1, $2, $3, $4, NULLIF($5, ''))`, id, user, it.name, it.category, it.outerwear)
	}
	outfit := func(name string, createdAt time.Time, pieces ...string) uuid.UUID {
		t.Helper()
		id := uuid.Must(uuid.NewV7())
		exec(`INSERT INTO outfits (id, user_id, name, created_at) VALUES ($1, $2, $3, $4)`, id, user, name, createdAt)
		for i, piece := range pieces {
			exec(`INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, $3)`, id, items[piece], i)
		}
		return id
	}
	day := func(outfitID uuid.UUID, d int) {
		t.Helper()
		exec(`INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, 'worn')`, user, time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC), outfitID)
	}
	saved := outfit("Weekend", time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), "Grey Tee", "Navy Chinos")
	day(saved, 1)
	made := outfit("Weekend (17 Dec)", converted, "Wool Coat", "Navy Chinos", "Chelsea Boots", "Grey Tee")
	day(made, 17)
	renamed := outfit("Boots Friday", converted, "Grey Tee", "Chelsea Boots")
	day(renamed, 18)
	orphaned := outfit("Weekend (19 Dec)", converted, "Navy Chinos", "Chelsea Boots")
	lookalike := outfit("Dinner (3 Dec)", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), "Grey Tee", "Chelsea Boots")
	day(lookalike, 3)

	gothreadstest.MigrateUpToAsOwner(t, pool, 20261230000200)

	tests := []struct {
		name      string
		outfit    uuid.UUID
		wantSaved bool
		wantName  string
	}{
		{name: "an outfit the user made stays saved", outfit: saved, wantSaved: true, wantName: "Weekend"},
		{name: "an outfit the conversion made is unsaved and named from its pieces", outfit: made, wantName: "Grey Tee + Navy Chinos"},
		{name: "a converted outfit the user renamed stays saved", outfit: renamed, wantSaved: true, wantName: "Boots Friday"},
		{name: "a dated name from another day stays saved", outfit: lookalike, wantSaved: true, wantName: "Dinner (3 Dec)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotSaved bool
			var gotName string
			require.NoError(t, pool.QueryRow(t.Context(), `SELECT saved, name FROM outfits WHERE id = $1`, tt.outfit).Scan(&gotSaved, &gotName))
			assert.Equal(t, tt.wantSaved, gotSaved)
			assert.Equal(t, tt.wantName, gotName)
		})
	}
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM outfits WHERE id = $1)`, orphaned).Scan(&exists))
	assert.False(t, exists, "a converted outfit no day uses any more is deleted")
	var forced int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE relname IN ('outfits', 'outfit_days', 'items') AND relforcerowsecurity`).Scan(&forced))
	assert.Equal(t, 3, forced, "row level security is forced again afterwards")

	exec(`DELETE FROM outfit_days WHERE outfit_id = $1`, made)

	require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM outfits WHERE id = $1)`, made).Scan(&exists))
	assert.False(t, exists, "clearing its last day deletes an unsaved outfit")

	gothreadstest.MigrateDownTo(t, pool, 20261230000100)
	var columns int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'outfits' AND column_name = 'saved'`).Scan(&columns))
	assert.Zero(t, columns)
}

func TestIntegrationUnsavedOutfitsMigrationAfterNoConversion(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261227150200)
	ctx := t.Context()
	user := createUser(t, pool)
	tee, jeans := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, id := range []uuid.UUID{tee, jeans} {
		_, err := pool.Exec(ctx, `INSERT INTO items (id, user_id, name, category) VALUES ($1, $2, 'Grey Tee', 'Tops')`, id, user)
		require.NoError(t, err)
	}
	weekend := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(ctx, `INSERT INTO outfits (id, user_id, name) VALUES ($1, $2, 'Weekend (17 Dec)')`, weekend, user)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, 0), ($1, $3, 1)`, weekend, tee, jeans)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, '2026-12-17', $2, 'planned')`, user, weekend)
	require.NoError(t, err)

	gothreadstest.MigrateUpToAsOwner(t, pool, 20261230000100)
	gothreadstest.MigrateUpToAsOwner(t, pool, 20261230000200)

	var outfits, saved int
	var name string
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE saved), max(name) FROM outfits WHERE user_id = $1`, user).Scan(&outfits, &saved, &name))
	assert.Equal(t, 1, outfits, "the conversion had nothing to convert, so nothing is created or deleted")
	assert.Equal(t, 1, saved, "an outfit made before the conversion stays saved, even with a dated name")
	assert.Equal(t, "Weekend (17 Dec)", name)
}
