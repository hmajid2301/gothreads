package store_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationImportStore_ReplaceAccountRoundTrip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sameUser bool
	}{
		{name: "into a second user"},
		{name: "over the same user", sameUser: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupImportStore(t)
			sourceID := createUser(t, env.pool)
			fx := seedEveryKind(t, env.owner, sourceID)
			targetID := sourceID
			if !tt.sameUser {
				targetID = createUser(t, env.pool)
				seedEveryKind(t, env.owner, targetID)
			}
			strangerID := createUser(t, env.pool)
			seedEveryKind(t, env.owner, strangerID)
			before, err := env.exports.Export(authContext(t.Context(), sourceID))
			require.NoError(t, err)
			targetCtx := authContext(t.Context(), targetID)
			oldKeys, err := env.imports.ImageKeys(targetCtx)
			require.NoError(t, err)

			replaced := roundTripExport(t, before)
			err = env.imports.ReplaceAccount(targetCtx, service.ReplaceAccountInput{UserID: targetID, Export: replaced, PurgeKeys: oldKeys})
			require.NoError(t, err)

			after, err := env.exports.Export(targetCtx)
			require.NoError(t, err)
			assert.Equal(t, normalisedExport(t, before), normalisedExport(t, after))
			assert.NotEqual(t, before.Items[0].ID, after.Items[0].ID, "every id is new")
			assert.Equal(t, "Selfridges", after.Items[0].Retailer)
			require.NotNil(t, after.Items[0].GroupID)
			assert.Equal(t, after.Items[0].GroupID, after.Items[1].GroupID, "copies stay grouped")
			assert.NotEqual(t, *before.Items[0].GroupID, *after.Items[0].GroupID)
			require.NotNil(t, after.Items[0].FitCheckID)
			assert.Equal(t, after.Fit.Checks[0].ID, *after.Items[0].FitCheckID)
			assert.Equal(t, after.Calendar[0].ID, *after.WearHistory[0].CalendarEntryID)
			require.Len(t, after.Calendar, 2)
			assert.Equal(t, []string{"Morning", "Evening"}, []string{after.Calendar[0].Label, after.Calendar[1].Label}, "entries keep their order")
			assert.Equal(t, []bool{false, true}, []bool{after.Calendar[0].Main, after.Calendar[1].Main}, "the chosen main outfit survives")
			assert.True(t, before.Calendar[0].CreatedAt.Equal(after.Calendar[0].CreatedAt))
			require.Len(t, after.WashEvents, 1)
			assert.Equal(t, after.Items[0].ID, after.WashEvents[0].ItemID, "wash events follow the new item ids")
			assert.Equal(t, 1, countRows(t, env.owner, "wash_events", strangerID), "other users keep theirs")
			require.Len(t, after.InsightStates, 2)
			assert.Equal(t, "never_worn:"+after.Items[1].ID.String(), after.InsightStates[1].Key, "insight keys follow the new item ids")
			assert.Equal(t, 2, countRows(t, env.owner, "insight_states", strangerID), "other users keep theirs")
			require.Len(t, after.Dismissals, 1, "dismissed look-alikes stay dismissed")
			assert.Equal(t, 1, countRows(t, env.owner, "item_duplicate_dismissals", strangerID), "other users keep theirs")
			require.NotNil(t, after.Items[0].InWashSince)
			assert.True(t, before.Items[0].InWashSince.Equal(*after.Items[0].InWashSince), "in wash since survives")
			assert.Equal(t, 0, countRows(t, env.owner, "share_links", targetID), "share links are revoked")
			assert.Equal(t, 1, countRows(t, env.owner, "share_links", strangerID), "other users keep theirs")
			assert.Equal(t, 3, countRows(t, env.owner, "items", strangerID))
			assert.ElementsMatch(t, oldKeys, purgeKeys(t, env.owner, targetID))
			assert.Equal(t, fx.outfitID, before.Outfits[0].ID)
		})
	}
}

func TestIntegrationImportStore_ReplaceAccountRecomputesWearCounts(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	ctx := authContext(t.Context(), userID)
	export, err := env.exports.Export(ctx)
	require.NoError(t, err)

	export.Items[0].WearCount = 40
	export.Items[0].WearsSinceWash = 9
	export.Items[2].WearsSinceWash = 0
	sameDay := export.WearHistory[0]
	sameDay.ID, sameDay.CalendarEntryID, sameDay.Source = uuid.Must(uuid.NewV7()), nil, string(service.WearSourceManual)
	export.WearHistory = append(export.WearHistory, sameDay)
	err = env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)})
	require.NoError(t, err)

	after, err := env.exports.Export(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, after.Items[0].WearCount, "wear count comes from wear history, once per day")
	assert.Equal(t, 1, after.Items[0].WearsSinceWash, "wears since wash is clamped to the wear count")
	assert.Equal(t, 1, after.Items[2].WearCount)
	assert.Equal(t, 0, after.Items[2].WearsSinceWash)
}

func TestIntegrationImportStore_ReplaceAccountCalendarOrder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(days []service.ExportCalendarDay)
	}{
		{name: "export with entry times", mutate: func([]service.ExportCalendarDay) {}},
		{name: "older export without entry times or a main outfit", mutate: func(days []service.ExportCalendarDay) {
			for i := range days {
				days[i].CreatedAt, days[i].Main = time.Time{}, false
			}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupImportStore(t)
			userID := createUser(t, env.pool)
			seedEveryKind(t, env.owner, userID)
			ctx := authContext(t.Context(), userID)
			export, err := env.exports.Export(ctx)
			require.NoError(t, err)
			tt.mutate(export.Calendar)

			for range 3 {
				err = env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)})
				require.NoError(t, err)

				after, err := env.exports.Export(ctx)
				require.NoError(t, err)
				require.Len(t, after.Calendar, 2)
				assert.Equal(t, []string{"Morning", "Evening"}, []string{after.Calendar[0].Label, after.Calendar[1].Label})
			}
		})
	}
}

func TestIntegrationImportStore_ReplaceAccountInWashSince(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	ctx := authContext(t.Context(), userID)
	export, err := env.exports.Export(ctx)
	require.NoError(t, err)
	stale := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	export.Items[0].InWashSince = nil
	export.Items[1].InWashSince = &stale
	err = env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)})
	require.NoError(t, err)

	after, err := env.exports.Export(ctx)
	require.NoError(t, err)
	require.True(t, after.Items[0].InWash)
	require.NotNil(t, after.Items[0].InWashSince, "an older export without the date starts the wash now")
	assert.WithinDuration(t, time.Now(), *after.Items[0].InWashSince, time.Minute)
	assert.False(t, after.Items[1].InWash)
	assert.Nil(t, after.Items[1].InWashSince, "a clean item has no in-wash date")
}

func TestIntegrationImportStore_ReplaceAccountTasteEnabled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		current  bool
		exported *bool
		want     bool
	}{
		{name: "an export with taste off turns it off", current: true, exported: new(false), want: false},
		{name: "an export with taste on turns it on", current: false, exported: new(true), want: true},
		{name: "an older export keeps taste off", current: false, want: false},
		{name: "an older export keeps taste on", current: true, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupImportStore(t)
			userID := createUser(t, env.pool)
			seedEveryKind(t, env.owner, userID)
			ctx := authContext(t.Context(), userID)
			export, err := env.exports.Export(ctx)
			require.NoError(t, err)
			require.NotNil(t, export.Settings.TasteEnabled, "exports carry the taste setting")
			setTasteEnabled(t, env.owner, userID, tt.current)

			export.Settings.TasteEnabled = tt.exported
			err = env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: roundTripExport(t, export)})
			require.NoError(t, err)

			after, err := env.exports.Export(ctx)
			require.NoError(t, err)
			require.NotNil(t, after.Settings.TasteEnabled)
			assert.Equal(t, tt.want, *after.Settings.TasteEnabled)
		})
	}
}

func TestIntegrationImportStore_ReplaceAccountRollsBack(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	seedEveryKind(t, env.owner, userID)
	ctx := authContext(t.Context(), userID)
	export, err := env.exports.Export(ctx)
	require.NoError(t, err)
	broken := roundTripExport(t, export)
	broken.Trips[0].Destination = "bad\x00name"

	err = env.imports.ReplaceAccount(ctx, service.ReplaceAccountInput{UserID: userID, Export: broken, PurgeKeys: []string{"k"}})

	require.Error(t, err)
	after, err := env.exports.Export(ctx)
	require.NoError(t, err)
	assert.Equal(t, export.Items[0].ID, after.Items[0].ID, "old data is intact")
	assert.Equal(t, 1, countRows(t, env.owner, "share_links", userID))
	assert.Empty(t, purgeKeys(t, env.owner, userID), "no purge is queued")
}

func TestIntegrationImportStore_Lifecycle(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	strangerID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	summary := service.ImportSummary{Version: 4, Counts: service.ImportCounts{Items: 3}}

	first, err := env.imports.CreateImport(ctx, service.CreateImportInput{ID: uuid.Must(uuid.NewV7()), ZipKey: "imports/a.zip", Summary: summary})
	require.NoError(t, err)
	second, err := env.imports.CreateImport(ctx, service.CreateImportInput{ID: uuid.Must(uuid.NewV7()), ZipKey: "imports/b.zip", Summary: summary})
	require.NoError(t, err)
	assert.Equal(t, service.ImportUploaded, first.Status)
	assert.Equal(t, 3, first.Summary.Counts.Items)

	_, err = env.imports.GetImport(authContext(t.Context(), strangerID), first.ID)
	require.ErrorIs(t, err, service.ErrNotFound, "another user can't read the import")

	running, err := env.imports.ImportRunning(ctx)
	require.NoError(t, err)
	assert.False(t, running)

	require.NoError(t, env.imports.StartImport(ctx, first.ID))
	var started bool
	require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT started_at IS NOT NULL FROM imports WHERE id = $1`, first.ID).Scan(&started))
	assert.True(t, started, "confirming sets started_at")
	running, err = env.imports.ImportRunning(ctx)
	require.NoError(t, err)
	assert.True(t, running)
	strangerRunning, err := env.imports.ImportRunning(authContext(t.Context(), strangerID))
	require.NoError(t, err)
	assert.False(t, strangerRunning)
	assert.Equal(t, 1, countImportJobs(t, env.owner, userID))

	require.ErrorIs(t, env.imports.StartImport(ctx, second.ID), service.ErrImportRunning)
	require.ErrorIs(t, env.imports.StartImport(ctx, first.ID), service.ErrImportNotReady)

	expires := time.Now().Add(service.ImportBackupTTL)
	require.NoError(t, env.imports.SetImportBackup(ctx, service.SetImportBackupInput{ID: first.ID, Key: "backups/a.zip", ExpiresAt: expires}))
	require.NoError(t, env.imports.FinishImport(ctx, service.FinishImportInput{ID: first.ID, Status: service.ImportDone, Stage: service.ImportStepDone}))
	got, err := env.imports.GetImport(ctx, first.ID)
	require.NoError(t, err)
	assert.Equal(t, service.ImportDone, got.Status)
	assert.Empty(t, got.ZipKey)
	assert.NotNil(t, got.FinishedAt)

	backups, err := env.imports.ListImportBackups(ctx)
	require.NoError(t, err)
	require.Len(t, backups, 1)
	assert.Equal(t, "backups/a.zip", backups[0].BackupKey)
}

func TestIntegrationImportStore_Cleanup(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	type row struct {
		user                      uuid.UUID
		status, zipKey, backupKey string
		created                   time.Time
		started, expires          *time.Time
	}
	insert := func(r row) uuid.UUID {
		t.Helper()
		id := uuid.Must(uuid.NewV7())
		if r.user.IsNil() {
			r.user = userID
		}
		_, err := env.owner.Exec(t.Context(), `INSERT INTO imports (id, user_id, status, zip_key, backup_key, created_at, started_at, backup_expires_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, r.user, r.status, r.zipKey, r.backupKey, r.created, r.started, r.expires)
		require.NoError(t, err)
		return id
	}
	now := time.Now()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	longAgo := now.Add(-3 * time.Hour)
	stale := insert(row{status: "uploaded", zipKey: "imports/stale.zip", created: now.Add(-25 * time.Hour)})
	rejected := insert(row{status: "uploaded", created: now.Add(-25 * time.Hour)})
	insert(row{status: "uploaded", zipKey: "imports/fresh.zip", created: now})
	expired := insert(row{status: "done", backupKey: "backups/old.zip", created: now.Add(-8 * 24 * time.Hour), expires: &past})
	insert(row{status: "done", backupKey: "backups/new.zip", created: now, expires: &future})
	stuck := insert(row{status: "running", zipKey: "imports/stuck.zip", created: longAgo, started: &longAgo})
	insert(row{user: otherID, status: "running", zipKey: "imports/late.zip", created: longAgo, started: &now})

	tasks, err := env.imports.ListImportCleanup(t.Context(), 100)

	require.NoError(t, err)
	assert.ElementsMatch(t, []service.ImportCleanupTask{
		{ID: stale, UserID: userID, Work: service.ImportCleanupStaleUpload},
		{ID: rejected, UserID: userID, Work: service.ImportCleanupStaleUpload},
		{ID: expired, UserID: userID, Work: service.ImportCleanupExpiredBackup},
		{ID: stuck, UserID: userID, Work: service.ImportCleanupStuckRunning},
	}, tasks, "an import confirmed long after its upload isn't stuck")

	require.NoError(t, env.imports.DeleteStaleImport(ctx, stale))
	require.NoError(t, env.imports.DeleteStaleImport(ctx, rejected))
	require.NoError(t, env.imports.ClearImportBackup(ctx, expired))
	failed, err := env.imports.FailStuckImport(ctx, stuck)
	require.NoError(t, err)
	assert.True(t, failed)

	tasks, err = env.imports.ListImportCleanup(t.Context(), 100)
	require.NoError(t, err)
	assert.Empty(t, tasks)
	_, err = env.imports.GetImport(ctx, stale)
	require.ErrorIs(t, err, service.ErrNotFound)
	got, err := env.imports.GetImport(ctx, stuck)
	require.NoError(t, err)
	assert.Equal(t, service.ImportFailed, got.Status)
	assert.Equal(t, "timed out", got.Error)
	assert.Empty(t, got.ZipKey)

	require.ErrorIs(t, env.imports.SetImportStage(ctx, stuck, service.ImportStepReplacing), service.ErrImportNotRunning)
	err = env.imports.FinishImport(ctx, service.FinishImportInput{ID: stuck, Status: service.ImportDone, Stage: service.ImportStepDone})
	require.ErrorIs(t, err, service.ErrImportNotRunning)
	got, err = env.imports.GetImport(ctx, stuck)
	require.NoError(t, err)
	assert.Equal(t, service.ImportFailed, got.Status, "a failed import isn't flipped back to done")
}

func TestIntegrationImportStore_CancelUserJobs(t *testing.T) {
	t.Parallel()

	env := setupImportStore(t)
	userID := createUser(t, env.pool)
	strangerID := createUser(t, env.pool)
	enqueue := func(kind string, user uuid.UUID) int64 {
		t.Helper()
		res, err := env.queue.Enqueue(t.Context(), storequeue.EnqueueInput{Kind: kind, Payload: map[string]string{"user_id": user.String()}, UserID: user.String()})
		require.NoError(t, err)
		return res.JobID
	}
	queued := enqueue("item.embed", userID)
	importJob := enqueue(service.ImportJobKind, userID)
	purgeJob := enqueue(service.AccountPurgeKeysJobKind, userID)
	strangerJob := enqueue("item.embed", strangerID)

	n, err := env.imports.CancelUserJobs(t.Context(), userID)

	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, "cancelled", jobState(t, env.owner, queued))
	assert.Equal(t, "available", jobState(t, env.owner, importJob), "the import itself keeps running")
	assert.Equal(t, "available", jobState(t, env.owner, purgeJob))
	assert.Equal(t, "available", jobState(t, env.owner, strangerJob), "other users' jobs are untouched")
}

type importStoreEnv struct {
	queue   *storequeue.Store
	pool    *pgxpool.Pool
	owner   *pgxpool.Pool
	imports *store.ImportStore
	exports *store.ExportStore
}

func setupImportStore(t *testing.T) importStoreEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	return importStoreEnv{
		queue: queue, pool: pool, owner: gothreadstest.OwnerPool(t, pool),
		imports: store.NewImportStore(pool, queue), exports: store.NewExportStore(pool),
	}
}

func roundTripExport(t *testing.T, e service.Export) service.Export {
	t.Helper()

	e.Version = service.ExportVersion
	data, err := json.Marshal(e)
	require.NoError(t, err)
	decoded, err := service.DecodeExport(data)
	require.NoError(t, err)
	for i := range e.Wishlist {
		for j := range e.Wishlist[i].Photos {
			decoded.Wishlist[i].Photos[j].Image.Data = e.Wishlist[i].Photos[j].Image.Data
		}
		for j := range e.Wishlist[i].Links {
			if img := e.Wishlist[i].Links[j].PreviewImage; img != nil {
				decoded.Wishlist[i].Links[j].PreviewImage.Data = img.Data
			}
		}
	}
	service.RemapExport(&decoded)
	n := 0
	rekey := func(img *service.ExportImage) {
		if img != nil && img.Key != "" {
			n++
			img.Key = fmt.Sprintf("imported/%d-%s", n, img.Key)
		}
	}
	for i := range decoded.Items {
		rekey(decoded.Items[i].Image)
		for j := range decoded.Items[i].Photos {
			rekey(&decoded.Items[i].Photos[j])
		}
		for j := range decoded.Items[i].FitPhotos {
			rekey(&decoded.Items[i].FitPhotos[j].Image)
		}
	}
	for i := range decoded.Outfits {
		for j := range decoded.Outfits[i].Photos {
			rekey(&decoded.Outfits[i].Photos[j])
		}
	}
	for i := range decoded.Calendar {
		rekey(decoded.Calendar[i].Photo)
	}
	for i := range decoded.Repairs {
		for j := range decoded.Repairs[i].Photos {
			rekey(&decoded.Repairs[i].Photos[j].Image)
		}
	}
	for i := range decoded.Fit.Guides {
		rekey(decoded.Fit.Guides[i].Image)
	}
	return decoded
}

var uuidPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

var importedKeyPattern = regexp.MustCompile(`imported/\d+-`)

// normalisedExport replaces every ID with its order of first appearance, so two
// exports of the same data under different IDs compare equal while references
// still have to point at the same rows.
func normalisedExport(t *testing.T, e service.Export) string {
	t.Helper()

	e.ExportedAt = time.Time{}
	e.User = service.ExportUser{}
	position := map[uuid.UUID]int{}
	for i, item := range e.Items {
		position[item.ID] = i
	}
	e.Dismissals = slices.Clone(e.Dismissals)
	for i, d := range e.Dismissals {
		if position[d.ItemID] > position[d.OtherItemID] {
			e.Dismissals[i].ItemID, e.Dismissals[i].OtherItemID = d.OtherItemID, d.ItemID
		}
	}
	data, err := json.MarshalIndent(e, "", " ")
	require.NoError(t, err)
	seen := map[string]string{}
	out := uuidPattern.ReplaceAllStringFunc(string(data), func(id string) string {
		if _, ok := seen[id]; !ok {
			seen[id] = fmt.Sprintf("id-%d", len(seen))
		}
		return seen[id]
	})
	return importedKeyPattern.ReplaceAllString(out, "")
}

func countImportJobs(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT count(*) FROM river_job WHERE args->>'user_id' = $1 AND args->>'kind' = $2 AND max_attempts = 1`,
		userID.String(), service.ImportJobKind,
	).Scan(&n))
	return n
}

func jobState(t *testing.T, pool *pgxpool.Pool, id int64) string {
	t.Helper()

	var state string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT state::text FROM river_job WHERE id = $1`, id).Scan(&state))
	return state
}

func setTasteEnabled(t *testing.T, owner *pgxpool.Pool, userID uuid.UUID, enabled bool) {
	t.Helper()

	_, err := owner.Exec(t.Context(), `INSERT INTO user_settings (user_id, taste_enabled) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET taste_enabled = EXCLUDED.taste_enabled`, userID, enabled)
	require.NoError(t, err)
}
