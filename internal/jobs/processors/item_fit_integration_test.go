package processors_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationItemFitJob(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	item, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Rust Bomber Jacket", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = env.fit.UploadFitPhoto(env.ctx, service.UploadFitPhotoInput{UserID: env.userID, ItemID: item.ID, Pose: service.FitPoseFront, ImageData: mustCreateProcessorTestPNG(t)})
	require.NoError(t, err)

	check, err := env.fit.StartCheck(env.ctx, env.userID, item.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", check.Status)
	require.Len(t, check.Rules, 5)

	queued := fetchStoredJobByID(t, env, check.JobID)
	assert.Equal(t, "ai", queued.Queue)
	assert.Equal(t, int16(1), queued.MaxAttempts)
	envelope := decodeEnvelope(t, queued.Args)
	assert.Equal(t, service.ItemFitJobKind, envelope.Kind)
	assert.Equal(t, check.ID.String(), envelope.Payload["check_id"])

	processor := &jobprocessors.ItemFit{Svc: env.fit}
	require.NoError(t, processor.Process(env.ctx, mustJSON(t, jobpayloads.ItemFitJob{JobID: check.JobID, CheckID: check.ID})))

	done, err := env.fit.GetCheck(env.ctx, item.ID, check.ID)
	require.NoError(t, err)
	assert.Equal(t, "done", done.Status)
	assert.Equal(t, service.FitBadly, done.Level)
	assert.Equal(t, []service.FitFinding{{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls", Pose: service.FitPoseFront}}, done.Findings)
	assert.Equal(t, string(db.JobStatusCompleted), fetchProcessorJob(t, env.ctx, env.pool, check.JobID).Status)

	got, err := env.items.GetItem(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, service.FitNone, got.Fit.Level, "a check alone never changes the item's fit")
}

func TestIntegrationCancelledFitJobRejectsLateResults(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	item, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Rust Bomber Jacket", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = env.fit.UploadFitPhoto(env.ctx, service.UploadFitPhotoInput{UserID: env.userID, ItemID: item.ID, Pose: service.FitPoseFront, ImageData: mustCreateProcessorTestPNG(t)})
	require.NoError(t, err)
	check, err := env.fit.StartCheck(env.ctx, env.userID, item.ID)
	require.NoError(t, err)
	jobs := appstore.NewItemUploadStore(db.New(env.pool))
	queue, err := storequeue.New(env.pool)
	require.NoError(t, err)
	cancel := appstore.NewAIJobCancellation(env.pool, queue)
	in := service.CancelAIJobInput{ID: check.JobID, UserID: env.userID, ResourceID: uuid.Must(uuid.NewV7()), Kind: service.ItemFitJobKind}
	require.ErrorIs(t, cancel.CancelAIJob(env.ctx, in), service.ErrNotFound)
	in.ResourceID = item.ID
	require.NoError(t, cancel.CancelAIJob(env.ctx, in))

	fit := appstore.NewFitStore(env.pool)
	err = fit.FinishFitCheck(env.ctx, service.FinishFitCheckParams{ID: check.ID, Status: "done", Level: service.FitBadly, Verdict: "Too tight"})
	require.ErrorIs(t, err, service.ErrJobCancelled)
	_, err = jobs.MarkJobFailed(env.ctx, check.JobID, "late failure")
	require.ErrorIs(t, err, service.ErrJobCancelled)
	processor := &jobprocessors.ItemFit{Svc: env.fit}
	require.ErrorIs(t, processor.Process(env.ctx, mustJSON(t, jobpayloads.ItemFitJob{JobID: check.JobID, CheckID: check.ID})), service.ErrJobCancelled)

	unchanged, err := fit.GetFitCheck(env.ctx, check.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", unchanged.Status)
	require.True(t, unchanged.Dismissed)
	require.Empty(t, unchanged.Verdict)
	require.Nil(t, unchanged.FinishedAt)
	require.Equal(t, service.JobStatusCancelled, fetchProcessorJob(t, env.ctx, env.pool, check.JobID).Status)
}

func TestIntegrationItemFitStartIsAtomic(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	qstore, err := storequeue.New(env.pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(env.pool, qstore)

	_, err = enqueuer.EnqueueItemFit(env.ctx, service.EnqueueItemFitInput{
		Job:     service.CreateJobInput{UserID: env.userID, Label: "Fit check", Payload: []byte(`{}`)},
		CheckID: uuid.Must(uuid.NewV7()),
		ItemID:  uuid.Must(uuid.NewV7()),
	})

	require.ErrorIs(t, err, service.ErrItemNotFound)
	var appJobs, riverJobs, checks int
	require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT count(*) FROM jobs`).Scan(&appJobs))
	require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job`).Scan(&riverJobs))
	require.NoError(t, env.pool.QueryRow(t.Context(), `SELECT count(*) FROM item_fit_checks`).Scan(&checks))
	assert.Zero(t, appJobs, "app job left behind")
	assert.Zero(t, riverJobs, "river job left behind")
	assert.Zero(t, checks, "check left behind")
}

func TestIntegrationItemFitJobDeletedItem(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	item, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	_, err = env.fit.UploadFitPhoto(env.ctx, service.UploadFitPhotoInput{UserID: env.userID, ItemID: item.ID, Pose: service.FitPoseFront, ImageData: mustCreateProcessorTestPNG(t)})
	require.NoError(t, err)
	check, err := env.fit.StartCheck(env.ctx, env.userID, item.ID)
	require.NoError(t, err)
	require.NoError(t, env.items.DeleteItem(env.ctx, item.ID))

	processor := &jobprocessors.ItemFit{Svc: env.fit}
	require.NoError(t, processor.Process(env.ctx, mustJSON(t, jobpayloads.ItemFitJob{JobID: check.JobID, CheckID: check.ID})))
	assert.Equal(t, string(db.JobStatusFailed), fetchProcessorJob(t, env.ctx, env.pool, check.JobID).Status)
}

func TestIntegrationFitCheckLifecycle(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	item, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Rust Bomber Jacket", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = env.fit.UploadFitPhoto(env.ctx, service.UploadFitPhotoInput{UserID: env.userID, ItemID: item.ID, Pose: service.FitPoseFront, ImageData: mustCreateProcessorTestPNG(t)})
	require.NoError(t, err)
	processor := &jobprocessors.ItemFit{Svc: env.fit}
	runCheck := func() service.FitCheck {
		check, err := env.fit.StartCheck(env.ctx, env.userID, item.ID)
		require.NoError(t, err)
		require.NoError(t, processor.Process(env.ctx, mustJSON(t, jobpayloads.ItemFitJob{JobID: check.JobID, CheckID: check.ID})))
		return check
	}

	first := runCheck()
	saved, err := env.fit.SaveCheck(env.ctx, service.SaveCheckInput{ItemID: item.ID, CheckID: first.ID, Level: service.FitWearable})
	require.NoError(t, err)
	assert.Equal(t, service.ItemFit{Level: service.FitWearable, SetAt: saved.Fit.SetAt, SetBy: service.FitSetByYou, CheckID: first.ID}, saved.Fit)

	_, err = env.fit.SaveCheck(env.ctx, service.SaveCheckInput{ItemID: item.ID, CheckID: first.ID, Level: service.FitWearable})
	require.NoError(t, err, "saving again at the same level is a no-op")
	_, err = env.fit.SaveCheck(env.ctx, service.SaveCheckInput{ItemID: item.ID, CheckID: first.ID, Level: service.FitWell})
	require.ErrorIs(t, err, service.ErrFitCheckState)
	events, err := appstore.NewFitStore(env.pool).ListFitEvents(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Len(t, events, 1, "repeated saves add no history")

	second := runCheck()
	require.NoError(t, env.fit.DiscardCheck(env.ctx, item.ID, second.ID))
	err = env.fit.DiscardCheck(env.ctx, item.ID, second.ID)
	require.ErrorIs(t, err, service.ErrFitCheckState)

	view, err := env.fit.ItemFitView(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, service.FitWearable, view.Item.Fit.Level)
	require.NotNil(t, view.LastCheck)
	assert.Equal(t, first.ID, view.LastCheck.ID)
	require.Len(t, view.Events, 1)
	assert.Equal(t, 5, view.RuleCount)
	assert.Len(t, view.Photos, 1)
}

func TestIntegrationFitCheckSaveIsAtomic(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	item, check := doneFitCheck(t, env)
	_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `
		CREATE FUNCTION fail_fit_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'boom'; END $$;
		CREATE TRIGGER fail_fit_event BEFORE INSERT ON item_fit_events FOR EACH ROW EXECUTE FUNCTION fail_fit_event();`)
	require.NoError(t, err)

	_, err = env.fit.SaveCheck(env.ctx, service.SaveCheckInput{ItemID: item.ID, CheckID: check.ID, Level: service.FitWearable})

	require.Error(t, err)
	got, err := env.fit.GetCheck(env.ctx, item.ID, check.ID)
	require.NoError(t, err)
	assert.Equal(t, "done", got.Status)
	unchanged, err := env.items.GetItem(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, service.FitNone, unchanged.Fit.Level)
}

func TestIntegrationFitCheckSaveRacesDiscard(t *testing.T) {
	t.Parallel()

	env := newFitJobEnv(t)
	for range 10 {
		item, check := doneFitCheck(t, env)
		start := make(chan struct{})
		errs := make(chan error, 2)
		go func() {
			<-start
			_, err := env.fit.SaveCheck(env.ctx, service.SaveCheckInput{ItemID: item.ID, CheckID: check.ID, Level: service.FitWearable})
			errs <- err
		}()
		go func() {
			<-start
			errs <- env.fit.DiscardCheck(env.ctx, item.ID, check.ID)
		}()
		close(start)
		first, second := <-errs, <-errs

		winners := 0
		for _, err := range []error{first, second} {
			if err == nil {
				winners++
				continue
			}
			require.ErrorIs(t, err, service.ErrFitCheckState)
		}
		assert.Equal(t, 1, winners)
		got, err := env.fit.GetCheck(env.ctx, item.ID, check.ID)
		require.NoError(t, err)
		saved, err := env.items.GetItem(env.ctx, item.ID)
		require.NoError(t, err)
		if got.Status == "saved" {
			assert.Equal(t, service.FitWearable, saved.Fit.Level)
		} else {
			assert.Equal(t, "discarded", got.Status)
			assert.Equal(t, service.FitNone, saved.Fit.Level)
		}
	}
}

type fitJobEnv struct {
	pool   *pgxpool.Pool
	ctx    context.Context
	userID uuid.UUID
	items  *service.ItemService
	fit    *service.FitService
}

func newFitJobEnv(t *testing.T) fitJobEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	uploads := appstore.NewItemUploadStore(queries)
	items := service.NewItemService(service.NewItemServiceInput{Objects: appstore.NewUploadObjectStore(pool), Logger: logger, Queries: queries, Transactions: appstore.NewItemTransactions(pool), Uploads: uploads})
	qstore, err := storequeue.New(pool)
	require.NoError(t, err)
	fit := service.NewFitService(service.FitServiceInput{
		Logger:     logger,
		Store:      appstore.NewFitStore(pool),
		Items:      items,
		Images:     newIntegrationMemoryPhotoStorage(),
		Analyzer:   integrationFitAnalyzer{},
		Jobs:       uploads,
		Dispatcher: jobprocessors.NewJobEnqueuer(pool, qstore),
	})
	userID := createProcessorUser(t, pool)
	return fitJobEnv{
		pool:   pool,
		ctx:    identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true}),
		userID: userID,
		items:  items,
		fit:    fit,
	}
}

func fetchStoredJobByID(t *testing.T, env fitJobEnv, jobID uuid.UUID) storedJob {
	t.Helper()

	var riverID int64
	require.NoError(t, env.pool.QueryRow(env.ctx, `SELECT river_job_id FROM jobs WHERE id = $1`, jobID).Scan(&riverID))
	return fetchStoredJob(t, env.ctx, env.pool, riverID)
}

type integrationFitAnalyzer struct{}

func (integrationFitAnalyzer) CheckFit(_ context.Context, in ai.CheckFitInput) (ai.CheckFitResult, error) {
	return ai.CheckFitResult{Level: 2, Verdict: "Too tight", Tip: "Size up", Findings: []ai.FitFindingResult{
		{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls", Pose: in.Photos[0].Pose},
	}}, nil
}

func (integrationFitAnalyzer) SuggestFitRules(context.Context, ai.SuggestFitRulesInput) ([]ai.FitRuleSuggestion, error) {
	return nil, nil
}

func doneFitCheck(t *testing.T, env fitJobEnv) (service.Item, service.FitCheck) {
	t.Helper()

	item, err := env.items.CreateItem(env.ctx, env.userID, service.CreateItemInput{Name: "Rust Bomber Jacket", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = env.fit.UploadFitPhoto(env.ctx, service.UploadFitPhotoInput{UserID: env.userID, ItemID: item.ID, Pose: service.FitPoseFront, ImageData: mustCreateProcessorTestPNG(t)})
	require.NoError(t, err)
	check, err := env.fit.StartCheck(env.ctx, env.userID, item.ID)
	require.NoError(t, err)
	processor := &jobprocessors.ItemFit{Svc: env.fit}
	require.NoError(t, processor.Process(env.ctx, mustJSON(t, jobpayloads.ItemFitJob{JobID: check.JobID, CheckID: check.ID})))
	return item, check
}
