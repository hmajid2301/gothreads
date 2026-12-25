package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationAccountStore_DeleteAccount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		email       func(uuid.UUID) string
		confirm     func(uuid.UUID) string
		wantDeleted bool
	}{
		{
			name:        "matching email deletes",
			email:       func(id uuid.UUID) string { return fmt.Sprintf("%s@test.com", id) },
			confirm:     func(id uuid.UUID) string { return fmt.Sprintf("%s@TEST.com", id) },
			wantDeleted: true,
		},
		{
			name:    "wrong email keeps the account",
			email:   func(id uuid.UUID) string { return fmt.Sprintf("%s@test.com", id) },
			confirm: func(uuid.UUID) string { return "someone@else.com" },
		},
		{
			name:        "no email accepts DELETE",
			email:       func(uuid.UUID) string { return "" },
			confirm:     func(uuid.UUID) string { return service.AccountDeleteConfirmNoEmail },
			wantDeleted: true,
		},
		{
			name:    "email account rejects DELETE",
			email:   func(id uuid.UUID) string { return fmt.Sprintf("%s@test.com", id) },
			confirm: func(uuid.UUID) string { return service.AccountDeleteConfirmNoEmail },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupAccountStore(t)
			userID := createUserWithEmail(t, env.pool, tt.email)
			strangerID := createUser(t, env.pool)
			seedAccountData(t, env.pool, userID)
			seedAccountData(t, env.pool, strangerID)

			got, err := env.accounts.DeleteAccount(authContext(t.Context(), userID), tt.confirm(userID))

			if !tt.wantDeleted {
				require.ErrorIs(t, err, service.ErrNotFound)
				assert.Equal(t, 1, countRows(t, env.owner, "users", userID))
				assert.Equal(t, 0, countPurgeJobs(t, env.owner, userID))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, userID, got)
			for _, table := range userTables {
				assert.Equal(t, 0, countRows(t, env.owner, table, userID), table)
				assert.Positive(t, countRows(t, env.owner, table, strangerID), "stranger %s", table)
			}
			assert.Equal(t, 0, countOutfitItems(t, env.owner, userID))

			job := purgeJob(t, env.owner, userID)
			assert.Equal(t, service.AccountPurgeStorageJobKind, job.Kind)
			assert.Equal(t, userID.String(), job.UserID)
			assert.JSONEq(t, fmt.Sprintf(`{"user_id":%q}`, userID), string(job.Payload))
			assert.WithinDuration(t, time.Now().Add(service.AccountPurgeDelay), job.ScheduledAt, time.Minute)
			assert.ElementsMatch(t, []string{"items/acct-cover.jpg", "outfit-days/acct-day.jpg"}, purgeKeys(t, env.owner, userID))
		})
	}
}

func TestIntegrationAccountStore_ImageKeys(t *testing.T) {
	t.Parallel()

	env := setupAccountStore(t)
	userID := createUser(t, env.pool)
	strangerID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	seedEveryKind(t, env.owner, strangerID)

	got, err := env.accounts.ImageKeys(authContext(t.Context(), userID))

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"items/shirt.jpg", "items/shirt-back.jpg", "items/fit-front.jpg", "items/guide.png", "items/repair.jpg",
		"outfit-photos/office.jpg", "outfit-days/a.jpg", "outfit-days/b.jpg",
	}, got)
}

func TestIntegrationAccountStore_DeleteAccountRequiresAuth(t *testing.T) {
	t.Parallel()

	env := setupAccountStore(t)
	userID := createUser(t, env.pool)

	_, err := env.accounts.DeleteAccount(authContext(t.Context(), uuid.Must(uuid.NewV7())), fmt.Sprintf("%s@test.com", userID))

	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, 1, countRows(t, env.pool, "users", userID))
}

var userTables = []string{"users", "items", "outfits", "wear_history", "outfit_days", "share_links", "user_settings", "jobs", "body_measurements", "my_sizes"}

type accountStoreEnv struct {
	pool     *pgxpool.Pool
	owner    *pgxpool.Pool
	accounts *store.AccountStore
}

func setupAccountStore(t *testing.T) accountStoreEnv {
	t.Helper()

	env := setupWearStore(t)
	queue, err := storequeue.New(env.pool)
	require.NoError(t, err)
	return accountStoreEnv{pool: env.pool, owner: env.owner, accounts: store.NewAccountStore(env.pool, queue)}
}

func createUserWithEmail(t *testing.T, pool *pgxpool.Pool, email func(uuid.UUID) string) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, email(id), "Test User", "test-sub-"+id.String(), "test",
	)
	require.NoError(t, err)
	return id
}

func seedAccountData(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) {
	t.Helper()

	queries := db.New(pool)
	ctx := authContext(t.Context(), userID)
	items := gothreadstest.NewItemService(pool)
	wear := store.NewWearStore(pool)

	item := createItem(t, ctx, items, userID)
	outfit := createOutfitWith(t, ctx, queries, userID, "Work", item.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := wear.SetOutfitDay(ctx, worn(day, outfit.ID))
	require.NoError(t, err)
	_, err = wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: day.AddDate(0, 0, 1), Source: service.WearSourceManual})
	require.NoError(t, err)
	_, err = store.NewShareStore(queries).CreateShareLink(ctx, service.CreateShareLinkParams{UserID: userID, Token: "tok-" + userID.String(), Label: "friends", OutfitID: &outfit.ID})
	require.NoError(t, err)
	require.NoError(t, store.NewSettingsStore(queries).SetLocation(ctx, userID, &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12}))
	sizes := store.NewSizesStore(pool)
	require.NoError(t, sizes.SetMeasurements(ctx, userID, map[service.MeasurementKind]int{service.MeasureHeight: 1778}))
	_, err = sizes.UpsertMySize(ctx, userID, service.MySize{Category: "Shoes", Size: service.Size{System: service.SizeUK, Value: "9"}})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE items SET image_url = '/images/items/acct-cover.jpg' WHERE id = $1`, item.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE outfit_days SET photo_url = '/images/outfit-days/acct-day.jpg' WHERE user_id = $1`, userID)
	require.NoError(t, err)
	_, err = store.NewItemUploadStore(queries).CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: service.ItemAnalyzeUploadJobKind, Status: "queued", Payload: []byte(`{}`)})
	require.NoError(t, err)
}

func countRows(t *testing.T, pool *pgxpool.Pool, table string, userID uuid.UUID) int {
	t.Helper()

	column := "user_id"
	if table == "users" {
		column = "id"
	}
	var n int
	require.NoError(t, pool.QueryRow(t.Context(), fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = $1", table, column), userID).Scan(&n))
	return n
}

func countOutfitItems(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM outfit_items oi JOIN outfits o ON o.id = oi.outfit_id WHERE o.user_id = $1`, userID).Scan(&n))
	return n
}

type storedPurgeJob struct {
	Kind        string
	UserID      string
	Payload     json.RawMessage
	ScheduledAt time.Time
}

func purgeJob(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) storedPurgeJob {
	t.Helper()

	var job storedPurgeJob
	err := pool.QueryRow(context.WithoutCancel(t.Context()),
		`SELECT args->>'kind', args->>'user_id', args->'payload', scheduled_at FROM river_job WHERE args->>'user_id' = $1 AND args->>'kind' = $2`,
		userID.String(), service.AccountPurgeStorageJobKind,
	).Scan(&job.Kind, &job.UserID, &job.Payload, &job.ScheduledAt)
	require.NoError(t, err)
	return job
}

func countPurgeJobs(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT count(*) FROM river_job WHERE args->>'user_id' = $1 AND args->>'kind' = $2`,
		userID.String(), service.AccountPurgeStorageJobKind,
	).Scan(&n))
	return n
}

func purgeKeys(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) []string {
	t.Helper()

	var keys []string
	rows, err := pool.Query(context.WithoutCancel(t.Context()),
		`SELECT jsonb_array_elements_text(args->'payload'->'keys') FROM river_job WHERE args->>'user_id' = $1 AND args->>'kind' = $2`,
		userID.String(), service.AccountPurgeKeysJobKind,
	)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var key string
		require.NoError(t, rows.Scan(&key))
		keys = append(keys, key)
	}
	require.NoError(t, rows.Err())
	return keys
}
