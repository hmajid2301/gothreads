package store_test

import (
	"context"
	"errors"
	"fmt"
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
			outfit := createOutfitWith(t, ctx, db.New(env.pool), owner, "Audit", item.ID)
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

func TestIntegrationItemPhotoConcurrentLimit(t *testing.T) {
	t.Parallel()
	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	ctx, cancel := context.WithTimeout(authContext(t.Context(), owner), 8*time.Second)
	defer cancel()
	item := createItem(t, ctx, env.items, owner)
	other := createItem(t, ctx, env.items, owner)
	transactions := store.NewItemTransactions(env.pool)
	first, err := env.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = first.Rollback(t.Context()) }()
	_, err = first.Exec(ctx, `SELECT id FROM items WHERE id = $1 FOR NO KEY UPDATE`, item.ID)
	require.NoError(t, err)
	_, err = db.New(first).CreateItemPhoto(ctx, db.CreateItemPhotoParams{ItemID: item.ID, ImageUrl: "first", MaxPhotos: 1})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: item.ID, ImageURL: "second", MaxPhotos: 1})
		done <- err
	}()
	waitForWriter(t, ctx, env.pool, first.Conn().PgConn().PID(), done)
	_, err = transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: other.ID, ImageURL: "other", MaxPhotos: 1})
	require.NoError(t, err)
	require.NoError(t, first.Commit(ctx))
	require.ErrorIs(t, <-done, service.ErrNotFound)
	count, err := db.New(env.pool).CountItemPhotos(ctx, item.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

func TestIntegrationItemPhotoJobsRaceForCoverAndLimit(t *testing.T) {
	t.Parallel()
	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	ctx, cancel := context.WithTimeout(authContext(t.Context(), owner), 8*time.Second)
	defer cancel()
	item := createItem(t, ctx, env.items, owner)
	transactions := store.NewItemTransactions(env.pool)
	jobs := store.NewItemUploadStore(db.New(env.pool))
	for i := range service.MaxItemPhotos - 1 {
		_, err := transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: item.ID, ImageURL: fmt.Sprintf("/images/old-%d.png", i), MaxPhotos: service.MaxItemPhotos})
		require.NoError(t, err)
	}
	inputs := make([]service.CompleteItemPhotoJobInput, 4)
	for i := range inputs {
		job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: service.ItemPhotoJobKind, Label: "photo", Status: service.JobStatusProcessing, Payload: []byte(`{}`)})
		require.NoError(t, err)
		key := fmt.Sprintf("items/%s/photos/%s/new-%d.png", owner, item.ID, i)
		require.NoError(t, transactions.RecordReplacementImage(ctx, key))
		inputs[i] = service.CompleteItemPhotoJobInput{JobID: job.ID, UserID: owner, ItemID: item.ID, UploadKey: key, MaxPhotos: service.MaxItemPhotos}
	}

	type outcome struct {
		result service.CompleteItemPhotoJobResult
		err    error
	}
	start := make(chan struct{})
	outcomes := make(chan outcome, len(inputs))
	for _, in := range inputs {
		go func() {
			<-start
			result, err := transactions.CompleteItemPhotoJob(ctx, in)
			outcomes <- outcome{result: result, err: err}
		}()
	}
	close(start)

	var covers, limited int
	var coverURL string
	for range inputs {
		got := <-outcomes
		if errors.Is(got.err, service.ErrItemPhotoLimit) {
			limited++
			continue
		}
		require.NoError(t, got.err)
		if got.result.BecameCover {
			covers++
			coverURL = got.result.Photo.ImageURL
		}
	}
	require.Equal(t, 1, covers, "only the first job sees the item without a cover")
	require.Equal(t, 2, limited, "jobs past the limit fail")
	saved, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, coverURL, saved.ImageURL)
	require.Len(t, saved.Photos, service.MaxItemPhotos)
}

func TestIntegrationItemWritesWaitForOwnerBeforeLockingRows(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"photo", "job completion"} {
		t.Run(name, func(t *testing.T) {
			env := setupWearStore(t)
			owner := createUser(t, env.pool)
			ctx, cancel := context.WithTimeout(authContext(t.Context(), owner), 8*time.Second)
			defer cancel()
			item := createItem(t, ctx, env.items, owner)
			jobs := store.NewItemUploadStore(db.New(env.pool))
			transactions := store.NewItemTransactions(env.pool)
			job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: "import_link", Label: "Import", Status: service.JobStatusProcessing, Payload: []byte(`{}`)})
			require.NoError(t, err)

			first, err := env.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = first.Rollback(t.Context()) }()
			_, err = first.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, owner)
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() {
				if name == "photo" {
					_, err := transactions.CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: item.ID, ImageURL: "photo", MaxPhotos: 1})
					done <- err
					return
				}
				_, err := transactions.CompleteItemJob(ctx, service.CompleteItemJobInput{JobID: job.ID, UserID: owner, Kind: job.Kind, Item: service.CreateItemInput{Name: "Imported tee", Category: "tops"}})
				done <- err
			}()
			waitForWriter(t, ctx, env.pool, first.Conn().PgConn().PID(), done)
			if name == "photo" {
				_, err = first.Exec(ctx, `SELECT id FROM items WHERE id = $1 FOR UPDATE NOWAIT`, item.ID)
			} else {
				_, err = first.Exec(ctx, `SELECT id FROM jobs WHERE id = $1 FOR UPDATE NOWAIT`, job.ID)
			}
			require.NoError(t, err, "the waiting writer must not hold a lock needed to cascade account deletion")
			require.NoError(t, first.Commit(ctx))
			require.NoError(t, <-done)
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
