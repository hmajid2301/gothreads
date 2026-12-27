package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_IdempotencyKey(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	outfit := createOutfitWith(t, ctx, db.New(env.pool), userID, "Oxford Monday", createItem(t, ctx, env.items, userID).ID)
	second := createOutfitWith(t, ctx, db.New(env.pool), userID, "Linen Tuesday", createItem(t, ctx, env.items, userID).ID)
	strangerOutfit := createOutfitWith(t, strangerCtx, db.New(env.pool), strangerID, "Flannel Friday", createItem(t, strangerCtx, env.items, strangerID).ID)
	planned := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: planned, OutfitID: outfit.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	keyA, keyB, keyC := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())

	steps := []struct {
		name     string
		ctx      context.Context
		outfitID uuid.UUID
		key      uuid.UUID
		confirm  bool
		wantErr  error
		wantAny  bool
	}{
		{name: "first write claims the key", ctx: ctx, outfitID: outfit.ID, key: keyA},
		{name: "the same key is a replay", ctx: ctx, outfitID: outfit.ID, key: keyA, wantErr: service.ErrRequestReplayed},
		{name: "another user can use the same key", ctx: strangerCtx, outfitID: strangerOutfit.ID, key: keyA},
		{name: "a failed write rolls the key back", ctx: ctx, outfitID: uuid.Must(uuid.NewV7()), key: keyB, wantAny: true},
		{name: "the rolled back key logs on retry", ctx: ctx, outfitID: second.ID, key: keyB},
		{name: "confirming a plan claims the key", ctx: ctx, key: keyC, confirm: true},
		{name: "confirming with a used key is a replay", ctx: ctx, key: keyA, confirm: true, wantErr: service.ErrRequestReplayed},
	}
	for _, step := range steps {
		if step.confirm {
			_, err = env.wear.ConfirmCalendarEntry(step.ctx, service.ConfirmCalendarEntryInput{Ref: service.EntryRef{Day: planned}, IdempotencyKey: step.key})
		} else {
			_, err = env.wear.SetOutfitDay(step.ctx, service.SetOutfitDayParams{Day: day, OutfitID: step.outfitID, Status: service.OutfitDayWorn, Append: true, IdempotencyKey: step.key})
		}

		switch {
		case step.wantErr != nil:
			require.ErrorIs(t, err, step.wantErr, step.name)
		case step.wantAny:
			require.Error(t, err, step.name)
		default:
			require.NoError(t, err, step.name)
		}
	}

	entries, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "keyA and keyB each log once")
}

func TestIntegrationWearStore_IdempotencyKeyRace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		commit  bool
		wantErr error
	}{
		{name: "a replay during the original waits and sees it logged", commit: true, wantErr: service.ErrRequestReplayed},
		{name: "a replay after the original rolls back logs it", commit: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx, cancel := context.WithTimeout(authContext(t.Context(), userID), 8*time.Second)
			defer cancel()
			outfit := createOutfitWith(t, ctx, db.New(env.pool), userID, "Oxford Monday", createItem(t, ctx, env.items, userID).ID)
			day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			key := uuid.Must(uuid.NewV4())
			original := beginInFlightWear(t, ctx, env.pool, inFlightWear{day: day, outfitID: outfit.ID, key: key})

			done := make(chan error, 1)
			go func() {
				_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfit.ID, Status: service.OutfitDayWorn, Append: true, IdempotencyKey: key})
				done <- err
			}()
			waitForWriter(t, ctx, env.pool, original.Conn().PgConn().PID(), done)
			if tt.commit {
				require.NoError(t, original.Commit(ctx))
			} else {
				require.NoError(t, original.Rollback(ctx))
			}
			err := <-done

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			entries, err := env.wear.ListOutfitDays(ctx, day, day)
			require.NoError(t, err)
			assert.Len(t, entries, 1)
			assert.Equal(t, 1, countCalendarWears(t, env, userID))
		})
	}
}

func TestIntegrationIdempotencyStore_Prune(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	keys := store.NewIdempotencyStore(pool)
	ctxA := authContext(t.Context(), createUser(t, pool))
	ctxB := authContext(t.Context(), createUser(t, pool))
	fresh, stale := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	for _, ctx := range []context.Context{ctxA, ctxB} {
		insertIdempotencyKey(t, ctx, pool, fresh, "13 days")
		insertIdempotencyKey(t, ctx, pool, stale, "15 days")
	}

	pruned, err := keys.PruneIdempotencyKeys(t.Context())

	require.NoError(t, err)
	assert.Equal(t, int64(2), pruned)
	for _, ctx := range []context.Context{ctxA, ctxB} {
		assert.Equal(t, []uuid.UUID{fresh}, listIdempotencyKeys(t, ctx, pool))
	}
}

type inFlightWear struct {
	day      time.Time
	outfitID uuid.UUID
	key      uuid.UUID
}

// Mirrors WearStore's write up to its commit, so the test decides when the original ends.
func beginInFlightWear(t *testing.T, ctx context.Context, pool *pgxpool.Pool, in inFlightWear) pgx.Tx {
	t.Helper()

	date := pgtype.Date{Time: in.day, Valid: true}
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(ctx)) })
	q := db.New(tx)
	require.NoError(t, q.LockCalendarDay(ctx, date))
	n, err := q.ClaimIdempotencyKey(ctx, in.key)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	_, err = q.SetOutfitDay(ctx, db.SetOutfitDayParams{WornOn: date, OutfitID: in.outfitID, Status: "worn", AppendEntry: true})
	require.NoError(t, err)
	return tx
}

func insertIdempotencyKey(t *testing.T, ctx context.Context, pool *pgxpool.Pool, key uuid.UUID, age string) {
	t.Helper()

	_, err := pool.Exec(ctx, `INSERT INTO idempotency_keys (user_id, key, created_at) VALUES (app_current_user_id(), $1, now() - $2::interval)`, key, age)
	require.NoError(t, err)
}

func listIdempotencyKeys(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []uuid.UUID {
	t.Helper()

	rows, err := pool.Query(ctx, `SELECT key FROM idempotency_keys`)
	require.NoError(t, err)
	var keys []uuid.UUID
	for rows.Next() {
		var key uuid.UUID
		require.NoError(t, rows.Scan(&key))
		keys = append(keys, key)
	}
	require.NoError(t, rows.Err())
	return keys
}
