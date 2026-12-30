package store_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

func TestIntegrationCalendarDayIsAnOutfitMigration(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261227150200)
	f := seedDayOutfitFixtures(t, pool)
	var wearsBefore int
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM wear_history").Scan(&wearsBefore))

	var forced int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_class WHERE relname IN ('outfit_days', 'outfits', 'outfit_tags', 'outfit_day_items', 'outfit_day_worn_items', 'wear_history', 'items') AND relforcerowsecurity`).Scan(&forced))
	require.Equal(t, 7, forced, "the tables force row level security, as on prod")

	gothreadstest.MigrateUpToAsOwner(t, pool, 20261230000100)

	tests := []struct {
		name       string
		entry      string
		wantOutfit string
		wantItems  []string
	}{
		{name: "worn day logged with another copy of the tee gets its own outfit", entry: "copy", wantOutfit: "created:Basics (17 Dec)", wantItems: []string{"tee copy", "jeans"}},
		{name: "a second day with the same logged set reuses that outfit", entry: "copy again", wantOutfit: "created:Basics (17 Dec)", wantItems: []string{"tee copy", "jeans"}},
		{name: "worn snapshot matching another outfit points at it", entry: "edited", wantOutfit: "Knit Day", wantItems: []string{"knit", "jeans"}},
		{name: "worn day without a snapshot follows its wear rows", entry: "hoodie", wantOutfit: "Basics", wantItems: []string{"tee", "jeans"}},
		{name: "planned swap becomes an outfit", entry: "planned swap", wantOutfit: "created:Basics (2 Jan)", wantItems: []string{"tee", "boots"}},
		{name: "worn day that matches keeps its outfit", entry: "matching worn", wantOutfit: "Basics", wantItems: []string{"tee", "jeans"}},
		{name: "planned day without a swap keeps its outfit", entry: "plain planned", wantOutfit: "Cable", wantItems: []string{"knit", "jeans", "boots"}},
		{name: "worn day with nothing logged keeps its outfit", entry: "unlogged", wantOutfit: "Cable", wantItems: []string{"knit", "jeans", "boots"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outfitID, items := entryOutfitItems(t, pool, f.entries[tt.entry])
			want, ok := f.outfits[tt.wantOutfit]
			if !ok {
				want = createdOutfitID(t, pool, f.user, tt.wantOutfit[len("created:"):])
			}
			assert.Equal(t, want, outfitID)
			wantItems := make([]uuid.UUID, len(tt.wantItems))
			for i, name := range tt.wantItems {
				wantItems[i] = f.items[name]
			}
			assert.ElementsMatch(t, wantItems, items)
		})
	}

	var created int
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM outfits WHERE user_id = $1", f.user).Scan(&created))
	assert.Equal(t, len(f.outfits)+2, created, "one outfit per distinct new set")
	var seasons []string
	var tags []string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT o.seasons, ARRAY(SELECT tag FROM outfit_tags WHERE outfit_id = o.id ORDER BY tag)
		FROM outfits o WHERE o.user_id = $1 AND o.name = 'Basics (17 Dec)'`, f.user).Scan(&seasons, &tags))
	assert.Equal(t, []string{"autumn"}, seasons)
	assert.Equal(t, []string{"casual", "weekend"}, tags)
	var wearsAfter int
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM wear_history").Scan(&wearsAfter))
	assert.Equal(t, wearsBefore, wearsAfter, "wear history is untouched")
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_class WHERE relname IN ('outfit_days', 'outfits', 'outfit_tags', 'wear_history', 'items') AND relforcerowsecurity`).Scan(&forced))
	assert.Equal(t, 5, forced, "row level security is forced again afterwards")
	var tables int
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_tables WHERE tablename IN ('outfit_day_items', 'outfit_day_worn_items')").Scan(&tables))
	assert.Zero(t, tables)

	gothreadstest.MigrateUpToAsOwner(t, pool, 20261230000200)

	var unsaved []string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT coalesce(array_agg(name ORDER BY name), '{}') FROM outfits WHERE user_id = $1 AND NOT saved`, f.user).Scan(&unsaved))
	assert.Equal(t, []string{"jeans + tee copy", "tee + boots"}, unsaved, "the outfits the conversion made are unsaved and named from their pieces")
	var savedExisting int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM outfits WHERE id = ANY($1) AND saved`, slices.Collect(maps.Values(f.outfits))).Scan(&savedExisting))
	assert.Equal(t, len(f.outfits), savedExisting, "every existing outfit stays saved")

	gothreadstest.MigrateDownTo(t, pool, 20261227150200)
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_tables WHERE tablename IN ('outfit_day_items', 'outfit_day_worn_items')").Scan(&tables))
	assert.Equal(t, 2, tables, "down recreates the empty tables")
}

type dayOutfitFixtures struct {
	user    uuid.UUID
	items   map[string]uuid.UUID
	outfits map[string]uuid.UUID
	entries map[string]uuid.UUID
}

func seedDayOutfitFixtures(t *testing.T, pool *pgxpool.Pool) dayOutfitFixtures {
	t.Helper()

	ctx := t.Context()
	f := dayOutfitFixtures{user: createUser(t, pool), items: map[string]uuid.UUID{}, outfits: map[string]uuid.UUID{}, entries: map[string]uuid.UUID{}}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	group := uuid.Must(uuid.NewV7())
	for _, name := range []string{"tee", "tee copy", "jeans", "knit", "hoodie", "boots"} {
		id := uuid.Must(uuid.NewV7())
		f.items[name] = id
		var groupID *uuid.UUID
		if name == "tee" || name == "tee copy" {
			groupID = &group
		}
		exec(`INSERT INTO items (id, user_id, name, category, group_id) VALUES ($1, $2, $3, 'Tops', $4)`, id, f.user, name, groupID)
	}
	outfit := func(name string, items ...string) {
		id := uuid.Must(uuid.NewV7())
		f.outfits[name] = id
		exec(`INSERT INTO outfits (id, user_id, name, seasons) VALUES ($1, $2, $3, '{autumn}')`, id, f.user, name)
		for i, item := range items {
			exec(`INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, $3)`, id, f.items[item], i)
		}
	}
	outfit("Basics", "tee", "jeans")
	outfit("Cable", "knit", "jeans", "boots")
	outfit("Knit Day", "knit", "jeans")
	outfit("Hoodie Layers", "tee", "jeans", "hoodie")
	exec(`INSERT INTO outfit_tags (user_id, outfit_id, tag) VALUES ($1, $2, 'weekend'), ($1, $2, 'casual')`, f.user, f.outfits["Basics"])

	entry := func(key, outfit, status string, day time.Time) uuid.UUID {
		id := uuid.Must(uuid.NewV7())
		f.entries[key] = id
		exec(`INSERT INTO outfit_days (id, user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, $4, $5)`, id, f.user, day, f.outfits[outfit], status)
		return id
	}
	wears := func(entryID uuid.UUID, day time.Time, items ...string) {
		for _, item := range items {
			exec(`INSERT INTO wear_history (user_id, item_id, worn_on, source, calendar_entry_id) VALUES ($1, $2, $3, 'calendar', $4)`, f.user, f.items[item], day, entryID)
		}
	}
	dec := func(d int) time.Time { return time.Date(2026, time.December, d, 0, 0, 0, 0, time.UTC) }

	copyDay := entry("copy", "Basics", "worn", dec(17))
	wears(copyDay, dec(17), "tee copy", "jeans")
	copyAgain := entry("copy again", "Basics", "worn", dec(18))
	wears(copyAgain, dec(18), "tee copy", "jeans")

	edited := entry("edited", "Cable", "worn", dec(22))
	wears(edited, dec(22), "knit", "jeans")
	for i, item := range []string{"knit", "jeans"} {
		exec(`INSERT INTO outfit_day_worn_items (user_id, entry_id, item_id, position) VALUES ($1, $2, $3, $4)`, f.user, edited, f.items[item], i)
	}

	hoodie := entry("hoodie", "Hoodie Layers", "worn", dec(23))
	wears(hoodie, dec(23), "tee", "jeans")

	swap := entry("planned swap", "Basics", "planned", time.Date(2027, time.January, 2, 0, 0, 0, 0, time.UTC))
	for i, item := range []string{"tee", "boots"} {
		exec(`INSERT INTO outfit_day_items (user_id, entry_id, item_id, position) VALUES ($1, $2, $3, $4)`, f.user, swap, f.items[item], i)
	}

	matching := entry("matching worn", "Basics", "worn", dec(24))
	wears(matching, dec(24), "tee", "jeans")
	entry("plain planned", "Cable", "planned", time.Date(2027, time.January, 3, 0, 0, 0, 0, time.UTC))
	entry("unlogged", "Cable", "worn", dec(26))
	return f
}

func entryOutfitItems(t *testing.T, pool *pgxpool.Pool, entryID uuid.UUID) (uuid.UUID, []uuid.UUID) {
	t.Helper()

	var outfitID uuid.UUID
	var items []uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT d.outfit_id, ARRAY(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = d.outfit_id ORDER BY oi.position)
		FROM outfit_days d WHERE d.id = $1`, entryID).Scan(&outfitID, &items))
	return outfitID, slices.Clip(items)
}

func createdOutfitID(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, name string) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT id FROM outfits WHERE user_id = $1 AND name = $2", userID, name).Scan(&id))
	return id
}
