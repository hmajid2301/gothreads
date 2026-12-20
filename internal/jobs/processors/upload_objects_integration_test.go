package processors_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"

	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
	"gothreads/internal/store/s3"
)

func TestIntegrationUploadObjectOwnership(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(t *testing.T, env *ownershipEnv, up ownershipUpload)
	}{
		{
			name: "known rollback releases the candidate and keeps the original for Retry",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `ALTER TABLE jobs ADD CONSTRAINT reject_completion CHECK (status <> 'completed')`)
				require.NoError(t, err)

				require.Error(t, env.process(t, up, 5))
				candidates := env.candidates(t, up)
				require.Len(t, candidates, 1)
				require.Equal(t, "claimed_for_delete", env.state(t, candidates[0]), "a known failure releases its candidate at once")
				env.clean(t)

				require.Equal(t, service.JobStatusFailed, env.job(t, up).Status)
				require.Empty(t, env.items(t))
				require.Equal(t, "deleted", env.state(t, candidates[0]))
				require.False(t, env.exists(t, candidates[0]))
				require.Equal(t, "owned", env.state(t, up.source))
				require.True(t, env.exists(t, up.source))
			},
		},
		{
			name: "lost commit reply after commit keeps the draft photo",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.completer.loseReply.Store(true)

				require.Error(t, env.process(t, up, 1))
				env.completer.loseReply.Store(false)
				require.NoError(t, env.process(t, up, 2))
				env.clean(t)

				env.requireDraftWithPhoto(t, up)
				require.Equal(t, "adopted", env.state(t, env.draftKey(t)))
			},
		},
		{
			name: "lost commit reply that rolled back leaves both owned until a later attempt settles them",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.completer.failUnknown.Store(true)

				require.Error(t, env.process(t, up, 1))
				env.clean(t)

				lost := env.candidates(t, up)
				require.Len(t, lost, 1)
				require.Equal(t, "owned", env.state(t, lost[0]))
				require.True(t, env.exists(t, lost[0]))
				require.Equal(t, "owned", env.state(t, up.source))

				env.completer.failUnknown.Store(false)
				require.NoError(t, env.process(t, up, 2))
				env.clean(t)

				env.requireDraftWithPhoto(t, up)
				require.Equal(t, "deleted", env.state(t, lost[0]))
				require.False(t, env.exists(t, lost[0]))
			},
		},
		{
			name: "duplicate attempts make one draft and clean every losing candidate",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				var wg sync.WaitGroup
				for attempt := range 3 {
					wg.Go(func() { _ = env.process(t, up, attempt+1) })
				}
				wg.Wait()
				env.clean(t)

				env.requireDraftWithPhoto(t, up)
				draft := env.draftKey(t)
				for _, key := range env.candidates(t, up) {
					if key == draft {
						continue
					}
					require.Equal(t, "deleted", env.state(t, key))
					require.False(t, env.exists(t, key))
				}
			},
		},
		{
			name: "replay after commit changes nothing",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				require.NoError(t, env.process(t, up, 1))
				require.Equal(t, "adopted", env.state(t, env.draftKey(t)), "completion adopts its candidate")
				require.Equal(t, "claimed_for_delete", env.state(t, up.source), "completion claims the original")
				env.clean(t)
				require.NoError(t, env.process(t, up, 2))
				env.clean(t)

				env.requireDraftWithPhoto(t, up)
				require.Len(t, env.candidates(t, up), 1)
			},
		},
		{
			name: "missing outfit stays Added and keeps its photo",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				up.outfitID = new(uuid.Must(uuid.NewV7()))

				require.NoError(t, env.process(t, up, 1))
				env.clean(t)

				env.requireDraftWithPhoto(t, up)
			},
		},
		{
			name: "failed delete is retried without touching the job or adding a draft",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.storage.failDeletes.Store(2)

				require.NoError(t, env.process(t, up, 1))
				env.clean(t)
				env.clean(t)

				require.Equal(t, "claimed_for_delete", env.state(t, up.source))
				attempts, lastErr := env.deleteFailures(t, up.source)
				require.Equal(t, 2, attempts)
				require.Contains(t, lastErr, "garage down")
				require.True(t, env.exists(t, up.source))

				env.clean(t)

				env.requireDraftWithPhoto(t, up)
			},
		},
		{
			name: "original owned by another job is never claimed by this completion",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				other := createProcessorJob(t, env.ctx, db.New(env.pool), env.userID, service.ItemAnalyzeUploadJobKind, "other.png")
				_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `UPDATE upload_objects SET job_id = $2 WHERE key = $1`, up.source, other)
				require.NoError(t, err)

				require.NoError(t, env.process(t, up, 1))
				env.clean(t)

				require.Equal(t, "owned", env.state(t, up.source))
				require.True(t, env.exists(t, up.source))
				require.True(t, env.exists(t, env.draftKey(t)))
			},
		},
		{
			name: "legacy job without a recorded original is adopted and claimed on completion",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `DELETE FROM upload_objects WHERE key = $1`, up.source)
				require.NoError(t, err)

				require.NoError(t, env.process(t, up, 1))
				env.clean(t)

				env.requireDraftWithPhoto(t, up)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			up := env.upload(t)

			tt.run(t, env, up)
		})
	}
}

func TestIntegrationUploadObjectCleanerNeverDeletesUsedOrUnresolvedCandidates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		jobStatus string
		retriedAs string
		usedBy    string
		wantState string
	}{
		{name: "running job keeps its candidate", jobStatus: "processing", wantState: "owned"},
		{name: "retrying job keeps its candidate", jobStatus: "retrying", wantState: "owned"},
		{name: "unconfirmed failure keeps its candidate", jobStatus: "failed", wantState: "owned"},
		{name: "completed job candidate on an item is adopted", jobStatus: "completed", usedBy: "item", wantState: "adopted"},
		{name: "completed job candidate on an item photo is adopted", jobStatus: "completed", usedBy: "photo", wantState: "adopted"},
		{name: "superseded job candidate is deleted", jobStatus: "failed", retriedAs: "x", wantState: "deleted"},
		{name: "completed job unused candidate is deleted", jobStatus: "completed", wantState: "deleted"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			jobID := createProcessorJob(t, env.ctx, db.New(env.pool), env.userID, service.ItemAnalyzeUploadJobKind, "orphan.png")
			key := fmt.Sprintf("items/%s/%s.png", env.userID, uuid.Must(uuid.NewV7()))
			require.NoError(t, appstore.NewUploadObjectStore(env.pool).RecordUploadCandidate(env.ctx, jobID, key))
			require.NoError(t, env.storage.UploadImage(env.ctx, env.userID, mustCreateProcessorTestPNG(t), key, "image/png"))
			_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(),
				`UPDATE jobs SET status = $2::job_status, payload = jsonb_build_object('retried_as', $3::text) WHERE id = $1`,
				jobID, tt.jobStatus, tt.retriedAs)
			require.NoError(t, err)
			env.useKey(t, tt.usedBy, key)

			env.clean(t)

			require.Equal(t, tt.wantState, env.state(t, key))
			require.Equal(t, tt.wantState != "deleted", env.exists(t, key))
		})
	}
}

func TestIntegrationReleaseUploadCandidateOnlyReleasesOwnedUnusedKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		state     string
		usedBy    string
		wantState string
	}{
		{name: "owned unused candidate is claimed", state: "owned", wantState: "claimed_for_delete"},
		{name: "adopted candidate stays adopted", state: "adopted", wantState: "adopted"},
		{name: "deleted candidate stays deleted", state: "deleted", wantState: "deleted"},
		{name: "candidate on an item stays owned", state: "owned", usedBy: "item", wantState: "owned"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			objects := appstore.NewUploadObjectStore(env.pool)
			jobID := createProcessorJob(t, env.ctx, db.New(env.pool), env.userID, service.ItemAnalyzeUploadJobKind, "candidate.png")
			key := fmt.Sprintf("items/%s/%s.png", env.userID, uuid.Must(uuid.NewV7()))
			require.NoError(t, objects.RecordUploadCandidate(env.ctx, jobID, key))
			_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `UPDATE upload_objects SET state = $2 WHERE key = $1`, key, tt.state)
			require.NoError(t, err)
			env.useKey(t, tt.usedBy, key)

			require.NoError(t, objects.ReleaseUploadCandidate(env.ctx, key))

			require.Equal(t, tt.wantState, env.state(t, key))
		})
	}
}

func TestIntegrationImportPhotoOwnership(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		failCommit    bool
		wantSettled   string
		wantAfterTick string
	}{
		{name: "completed import adopts its photo", wantSettled: "adopted", wantAfterTick: "adopted"},
		{name: "known completion failure releases its photo", failCommit: true, wantSettled: "claimed_for_delete", wantAfterTick: "deleted"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			queries := db.New(env.pool)
			objects := appstore.NewUploadObjectStore(env.pool)
			svc := service.NewProductImportService(service.NewProductImportServiceInput{
				Logger:       slog.New(slog.DiscardHandler),
				Scraper:      photoScraper{image: mustCreateProcessorTestPNG(t)},
				Photos:       env.storage,
				Materials:    queries,
				Transactions: appstore.NewItemTransactions(env.pool),
				Jobs:         appstore.NewItemUploadStore(queries),
				Objects:      objects,
			})
			jobID := createProcessorJob(t, env.ctx, queries, env.userID, service.ItemImportLinkJobKind, "https://shop.example/tee")
			if tt.failCommit {
				_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `ALTER TABLE jobs ADD CONSTRAINT reject_completion CHECK (status <> 'completed')`)
				require.NoError(t, err)
			}

			err := (&jobprocessors.ImportLink{Svc: svc}).Process(env.ctx, mustJSON(t, jobpayloads.ImportLinkJob{JobID: jobID, SourceURL: "https://shop.example/tee"}))
			keys := env.candidates(t, ownershipUpload{jobID: jobID})
			require.Len(t, keys, 1)
			require.Equal(t, tt.wantSettled, env.state(t, keys[0]))
			env.clean(t)

			require.Equal(t, tt.wantAfterTick, env.state(t, keys[0]))
			require.Equal(t, tt.wantAfterTick != "deleted", env.exists(t, keys[0]))
			if tt.failCommit {
				require.Error(t, err)
				require.Empty(t, env.items(t))
				return
			}
			require.NoError(t, err)
			require.Equal(t, keys[0], env.draftKey(t), "the committed draft's photo must still exist")
		})
	}
}

type ownershipEnv struct {
	pool      *pgxpool.Pool
	ctx       context.Context
	userID    uuid.UUID
	svc       *service.ItemService
	storage   *flakyDeleteStorage
	completer *lossyCompleter
	cleaner   *service.UploadObjectCleaner
	objects   *appstore.UploadObjectStore
}

type ownershipUpload struct {
	jobID    uuid.UUID
	source   string
	outfitID *uuid.UUID
}

type photoScraper struct {
	image []byte
}

type flakyDeleteStorage struct {
	*s3.S3Client
	failDeletes atomic.Int32
}

type lossyCompleter struct {
	*appstore.ItemTransactions
	loseReply   atomic.Bool
	failUnknown atomic.Bool
}

func newOwnershipEnv(t *testing.T) *ownershipEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	storage := &flakyDeleteStorage{S3Client: newOwnershipS3Client(t, logger)}
	completer := &lossyCompleter{ItemTransactions: appstore.NewItemTransactions(pool)}
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	objects := appstore.NewUploadObjectStore(pool)
	svc := service.NewItemService(service.NewItemServiceInput{
		Logger: logger, Queries: queries, Transactions: completer, Uploads: appstore.NewItemUploadStore(queries),
		Images:  service.ItemImagePipeline{Storage: storage, BackgroundRemover: integrationBgRemover{}},
		AI:      service.ItemAI{Analyzer: integrationImageDescriber{}},
		Jobs:    jobprocessors.NewJobEnqueuer(pool, queue),
		Objects: objects,
	}).WithOutfits(appstore.NewOutfitItemAppender(queries))
	cleaner, err := service.NewUploadObjectCleaner(service.NewUploadObjectCleanerInput{
		Store: objects, Objects: storage, Logger: logger, Meter: noop.NewMeterProvider().Meter("test"),
	})
	require.NoError(t, err)
	userID := createProcessorUser(t, pool)
	return &ownershipEnv{
		pool: pool, ctx: identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true}),
		userID: userID, svc: svc, storage: storage, completer: completer, cleaner: cleaner, objects: objects,
	}
}

func newOwnershipS3Client(t *testing.T, logger *slog.Logger) *s3.S3Client {
	t.Helper()
	gothreadstest.SetTestEnvDefaults()
	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)
	client, err := s3.NewS3Client(conf.S3, logger)
	require.NoError(t, err)
	require.NoError(t, client.EnsureBucket(t.Context()))
	return client
}

func (e *ownershipEnv) upload(t *testing.T) ownershipUpload {
	t.Helper()
	result, err := e.svc.UploadAndAnalyzeMany(e.ctx, e.userID, service.UploadAndAnalyzeManyInput{
		Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: mustCreateProcessorTestPNG(t)}},
	})
	require.NoError(t, err)
	require.Len(t, result.Uploads, 1)
	require.Equal(t, service.ItemUploadStatusQueued, result.Uploads[0].Status)
	job := e.jobByID(t, result.Uploads[0].ID)
	state, err := jobpayloads.UnmarshalAnalyzeUploadState(job.Payload)
	require.NoError(t, err)
	require.Equal(t, "owned", e.state(t, state.SourceImageKey), "dispatch records the original")
	return ownershipUpload{jobID: job.ID, source: state.SourceImageKey}
}

func (e *ownershipEnv) process(t *testing.T, up ownershipUpload, attempt int) error {
	t.Helper()
	ctx := service.ContextWithJobAttempt(e.ctx, service.JobAttempt{Attempt: attempt, MaxAttempts: 5})
	return (&jobprocessors.AnalyzeUpload{Svc: e.svc}).Process(ctx, mustJSON(t, jobpayloads.AnalyzeUploadJob{
		JobID: up.jobID, SourceImageKey: up.source, SourceContentType: "image/png", SourceFilename: "shirt.png", OutfitID: up.outfitID,
	}))
}

func (e *ownershipEnv) clean(t *testing.T) {
	t.Helper()
	_ = e.cleaner.RunOnce(t.Context())
}

func (e *ownershipEnv) requireDraftWithPhoto(t *testing.T, up ownershipUpload) {
	t.Helper()
	require.Equal(t, service.JobStatusCompleted, e.job(t, up).Status)
	upload, err := e.svc.GetItemUpload(e.ctx, e.userID, up.jobID)
	require.NoError(t, err)
	require.Equal(t, service.ItemUploadStatusCompleted, upload.Status)
	items := e.items(t)
	require.Len(t, items, 1)
	key := e.draftKey(t)
	require.True(t, e.exists(t, key), "the committed draft's photo must still exist")
	require.Equal(t, "deleted", e.state(t, up.source))
	require.False(t, e.exists(t, up.source))
}

func (e *ownershipEnv) draftKey(t *testing.T) string {
	t.Helper()
	items := e.items(t)
	require.Len(t, items, 1)
	key, ok := strings.CutPrefix(items[0].ImageURL, "/images/")
	require.True(t, ok)
	return key
}

func (e *ownershipEnv) items(t *testing.T) []service.Item {
	t.Helper()
	items, err := e.svc.ListItems(e.ctx)
	require.NoError(t, err)
	return items
}

func (e *ownershipEnv) job(t *testing.T, up ownershipUpload) service.JobSnapshot {
	t.Helper()
	return e.jobByID(t, up.jobID)
}

func (e *ownershipEnv) jobByID(t *testing.T, id uuid.UUID) service.JobSnapshot {
	t.Helper()
	job, err := appstore.NewItemUploadStore(db.New(e.pool)).GetJob(e.ctx, e.userID, id)
	require.NoError(t, err)
	return job
}

func (e *ownershipEnv) state(t *testing.T, key string) string {
	t.Helper()
	state, err := db.New(e.pool).GetUploadObjectState(e.ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	require.NoError(t, err)
	return state
}

func (e *ownershipEnv) candidates(t *testing.T, up ownershipUpload) []string {
	t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT key FROM upload_objects WHERE job_id = $1 AND role = 'candidate' ORDER BY created_at`, up.jobID)
	require.NoError(t, err)
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return keys
}

func (e *ownershipEnv) deleteFailures(t *testing.T, key string) (int, string) {
	t.Helper()
	var attempts int
	var lastErr string
	err := e.pool.QueryRow(e.ctx, `SELECT delete_attempts, COALESCE(last_error, '') FROM upload_objects WHERE key = $1`, key).Scan(&attempts, &lastErr)
	require.NoError(t, err)
	return attempts, lastErr
}

func (e *ownershipEnv) exists(t *testing.T, key string) bool {
	t.Helper()
	_, _, err := e.storage.GetImage(t.Context(), key)
	return err == nil
}

func (e *ownershipEnv) useKey(t *testing.T, usedBy, key string) {
	t.Helper()
	if usedBy == "" {
		return
	}
	item, err := e.svc.CreateItem(e.ctx, e.userID, service.CreateItemInput{Name: "Kept", Category: "Tops"})
	require.NoError(t, err)
	owner := gothreadstest.OwnerPool(t, e.pool)
	if usedBy == "item" {
		_, err = owner.Exec(t.Context(), `UPDATE items SET image_url = $2 WHERE id = $1`, item.ID, fmt.Sprintf("/images/%s", key))
	} else {
		_, err = owner.Exec(t.Context(), `INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, $3)`, e.userID, item.ID, fmt.Sprintf("/images/%s", key))
	}
	require.NoError(t, err)
}

func (s *flakyDeleteStorage) DeleteImage(ctx context.Context, key string) error {
	if s.failDeletes.Add(-1) >= 0 {
		return errors.New("garage down")
	}
	return s.S3Client.DeleteImage(ctx, key)
}

func (c *lossyCompleter) CompleteItemJob(ctx context.Context, input service.CompleteItemJobInput) (service.CompleteItemJobResult, error) {
	if c.failUnknown.Load() {
		return service.CompleteItemJobResult{}, fmt.Errorf("failed to save item job result: %w", service.ErrItemJobCommitUnknown)
	}
	result, err := c.ItemTransactions.CompleteItemJob(ctx, input)
	if err == nil && c.loseReply.Load() {
		return service.CompleteItemJobResult{}, fmt.Errorf("failed to save item job result: %w", service.ErrItemJobCommitUnknown)
	}
	return result, err
}

func (photoScraper) ScrapePage(context.Context, string) (service.ProductPage, error) {
	return service.ProductPage{Details: service.ProductDetails{
		Title: "Tee", Category: "Tops", ImageURLs: []string{"https://shop.example/tee.png"},
	}}, nil
}

func (photoScraper) ParsePage(string, string) (service.ProductPage, error) {
	return service.ProductPage{}, errors.New("not used")
}

func (s photoScraper) FetchImage(context.Context, string) ([]byte, string, error) {
	return s.image, "image/png", nil
}
