package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service/achievements"
	"gothreads/internal/store"
)

func TestIntegrationAchievementSweep(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	st := store.NewAchievementStore(pool)
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	svc := achievements.NewService(achievements.NewServiceInput{Store: st}).WithNow(func() time.Time { return now })
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	boots, tee := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	outfitID, entryID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO items (id, user_id, name, category) VALUES ($1, $3, 'Boots', 'Footwear'), ($2, $3, 'Tee', 'Tops')`, boots, tee, userID)
	exec(`INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, $3, 'manual'), ($1, $4, $5, 'manual')`, userID, boots, today.AddDate(0, 0, -40), tee, today.AddDate(0, 0, -6))
	exec(`INSERT INTO outfits (id, user_id, name) VALUES ($1, $2, 'Weekend')`, outfitID, userID)
	exec(`INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, 0), ($1, $3, 1)`, outfitID, boots, tee)
	exec(`INSERT INTO outfit_days (id, user_id, worn_on, outfit_id, status, photo_url) VALUES ($1, $2, $3, $4, 'worn', '/images/outfit-days/a.jpg')`, entryID, userID, today.AddDate(0, 0, -40), outfitID)

	snap, err := st.LoadSnapshot(ctx)
	require.NoError(t, err)
	require.Len(t, snap.Entries, 1)
	assert.ElementsMatch(t, []uuid.UUID{boots, tee}, snap.Entries[0].ItemIDs)
	assert.Len(t, snap.Wears, 2)

	first, err := svc.Sweep(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, first)
	assert.Equal(t, map[string]bool{
		"first_wear:Boots":   true,
		"first_wear:Tee":     false,
		"first_outfit_photo": true,
	}, seenByKey(t, ctx, svc, map[uuid.UUID]string{boots: "Boots", tee: "Tee"}))

	before := listAll(t, ctx, svc)
	again, err := svc.Sweep(ctx)
	require.NoError(t, err)
	assert.Zero(t, again, "a second sweep inserts nothing")
	assert.Equal(t, before, listAll(t, ctx, svc))

	coat := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO items (id, user_id, name, category) VALUES ($1, $2, 'Coat', 'Outerwear')`, coat, userID)
	exec(`INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, $3, 'manual')`, userID, coat, today.AddDate(0, 0, -100))
	_, err = svc.Sweep(ctx)
	require.NoError(t, err)
	assert.False(t, seenByKey(t, ctx, svc, map[uuid.UUID]string{coat: "Coat"})["first_wear:Coat"], "a backdated award after the backfill stays unseen")

	unseen, err := svc.ListUnseen(ctx, []achievements.Kind{achievements.KindFirstWear})
	require.NoError(t, err)
	require.Len(t, unseen, 2)
	counts, err := svc.CountByKind(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[achievements.Kind]int{achievements.KindFirstWear: 3, achievements.KindFirstOutfitPhoto: 1}, counts)

	strangerCtx := authContext(t.Context(), createUser(t, pool))
	marked, err := svc.MarkSeen(strangerCtx, []uuid.UUID{unseen[0].ID, unseen[1].ID})
	require.NoError(t, err)
	assert.Zero(t, marked, "RLS hides another user's achievements")
	assert.Empty(t, listAll(t, strangerCtx, svc))

	marked, err = svc.MarkSeen(ctx, []uuid.UUID{unseen[0].ID, unseen[1].ID})
	require.NoError(t, err)
	assert.Equal(t, 2, marked)
	tripped, err := svc.List(ctx, achievements.ListInput{Since: today.AddDate(0, 0, -50), Kind: achievements.KindFirstOutfitPhoto})
	require.NoError(t, err)
	require.Len(t, tripped, 1)
	assert.Equal(t, outfitID, tripped[0].OutfitID)
}

func TestIntegrationAchievementSweepYear(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	svc := achievements.NewService(achievements.NewServiceInput{Store: store.NewAchievementStore(pool)})
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	seedYearOfWears(t, pool, userID)

	n, err := svc.Sweep(ctx)

	require.NoError(t, err)
	assert.Positive(t, n)
	counts, err := svc.CountByKind(ctx)
	require.NoError(t, err)
	assert.Equal(t, 52, counts[achievements.KindWeekLogged])

	_, err = pool.Exec(ctx, `
		INSERT INTO outfit_days (user_id, worn_on, outfit_id, status)
		SELECT $1, current_date - 365, id, 'worn' FROM outfits WHERE user_id = $1`, userID)
	require.NoError(t, err)
	again, err := svc.Sweep(ctx)
	require.NoError(t, err)
	assert.Zero(t, again, "backfilling the day before the streak must not re-award its weeks")
}

func listAll(t *testing.T, ctx context.Context, svc *achievements.Service) []achievements.Achievement {
	t.Helper()
	list, err := svc.List(ctx, achievements.ListInput{Since: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	return list
}

// seenByKey keys achievements as kind:item-name, or just kind when they have no item.
func seenByKey(t *testing.T, ctx context.Context, svc *achievements.Service, names map[uuid.UUID]string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, a := range listAll(t, ctx, svc) {
		key := string(a.Kind)
		if a.ItemID != uuid.Nil {
			name, ok := names[a.ItemID]
			if !ok {
				continue
			}
			key = fmt.Sprintf("%s:%s", key, name)
		}
		out[key] = a.SeenAt != nil
	}
	return out
}

// seedYearOfWears logs 60 items worn four at a time, every day for a year, with a worn calendar entry per day.
func seedYearOfWears(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) {
	t.Helper()
	ctx := authContext(t.Context(), userID)
	_, err := pool.Exec(ctx, `
		WITH made AS (
			INSERT INTO items (user_id, name, category, price_minor, currency, color_swatch)
			SELECT $1, 'Item ' || n, 'Tops', 2000 + n * 100, 'GBP', (ARRAY['Navy', 'Grey', 'White'])[1 + n % 3]
			FROM generate_series(1, 60) AS n
			RETURNING id, split_part(name, ' ', 2)::int AS n
		), outfit AS (
			INSERT INTO outfits (user_id, name) VALUES ($1, 'Daily') RETURNING id
		), days AS (
			SELECT d::date AS day, row_number() OVER (ORDER BY d) AS n
			FROM generate_series(current_date - 364, current_date, interval '1 day') AS d
		), entries AS (
			INSERT INTO outfit_days (user_id, worn_on, outfit_id, status)
			SELECT $1, days.day, outfit.id, 'worn' FROM days, outfit
			RETURNING id, worn_on
		), worn AS (
			INSERT INTO wear_history (user_id, item_id, worn_on, source, calendar_entry_id)
			SELECT $1, made.id, entries.worn_on, 'calendar', entries.id
			FROM entries JOIN days ON days.day = entries.worn_on
			JOIN made ON made.n IN ((days.n * 4) % 60 + 1, (days.n * 4 + 1) % 60 + 1, (days.n * 4 + 2) % 60 + 1, (days.n * 7 + 3) % 60 + 1)
			RETURNING id
		)
		SELECT count(*) FROM worn`, userID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE items i SET wear_count = (SELECT count(*) FROM wear_history w WHERE w.item_id = i.id)`)
	require.NoError(t, err)
}
