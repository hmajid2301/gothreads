package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationCalendarConcurrentMutations(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		clear bool
		want  int
	}{
		{name: "identical requests count one wear", want: 1},
		{name: "clear removes the just-committed wear", clear: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := setupWearStore(t)
			owner := createUser(t, env.pool)
			ctx, cancel := context.WithTimeout(authContext(t.Context(), owner), 8*time.Second)
			defer cancel()
			item := createItem(t, ctx, env.items, owner)
			outfit := createOutfitWith(t, ctx, store.NewOutfitStore(db.New(env.pool)), owner, "Audit", item.ID)
			day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			date := pgtype.Date{Time: day, Valid: true}
			if tt.clear {
				_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfit.ID, Status: service.OutfitDayPlanned})
				require.NoError(t, err)
			}

			first, err := env.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = first.Rollback(t.Context()) }()
			_, err = first.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_current_user_id()::text || ':' || ($1::date - DATE '2000-01-01')::text, 0))`, date)
			require.NoError(t, err)
			_, err = db.New(first).SetOutfitDay(ctx, db.SetOutfitDayParams{WornOn: date, OutfitID: outfit.ID, Status: "worn"})
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() {
				if tt.clear {
					done <- env.wear.ClearOutfitDay(ctx, day)
					return
				}
				_, err := env.wear.SetOutfitDay(ctx, worn(day, outfit.ID))
				done <- err
			}()
			waitForWriter(t, ctx, env.pool, first.Conn().PgConn().PID(), done)
			require.NoError(t, first.Commit(ctx))
			require.NoError(t, <-done)
			days, err := env.wear.ListOutfitDays(ctx, day, day)
			require.NoError(t, err)
			require.Len(t, days, tt.want)
			require.Equal(t, tt.want, countCalendarWears(t, env, owner))
			assertWears(t, env, ctx, map[uuid.UUID]int{item.ID: tt.want})
		})
	}
}

func waitForWriter(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pid uint32, done <-chan error) {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("concurrent write finished without waiting: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick.C:
			var blocked bool
			err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND $1::int = ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked)
			require.NoError(t, err)
			if blocked {
				return
			}
		}
	}
}
