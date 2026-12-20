package processors_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/riverqueue/river/rivertype"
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

func TestIntegrationAnalyzeUploadOutcomes(t *testing.T) {
	t.Parallel()

	type step struct {
		attempt    int
		wantStatus service.ItemUploadStatus
		wantError  string
		wantCancel bool
	}
	const aiFailed = "AI couldn't tag this photo. Try again, or use Quick Add."
	tests := []struct {
		name      string
		aiFails   int32
		image     []byte
		steps     []step
		wantItems int
	}{
		{
			name:    "temporary failure then success",
			aiFails: 1,
			steps: []step{
				{attempt: 1, wantStatus: service.ItemUploadStatusRetrying},
				{attempt: 2, wantStatus: service.ItemUploadStatusCompleted},
			},
			wantItems: 1,
		},
		{
			name:    "retry exhaustion fails only on the last attempt",
			aiFails: 5,
			steps: []step{
				{attempt: 1, wantStatus: service.ItemUploadStatusRetrying},
				{attempt: 4, wantStatus: service.ItemUploadStatusRetrying},
				{attempt: 5, wantStatus: service.ItemUploadStatusFailed, wantError: aiFailed},
			},
		},
		{
			name:  "unreadable photo fails at once and stops River",
			image: []byte("not an image"),
			steps: []step{
				{attempt: 1, wantStatus: service.ItemUploadStatusFailed, wantError: "Couldn't read that photo. Try a JPG, PNG or WebP.", wantCancel: true},
			},
		},
		{
			name: "replay after commit keeps the result",
			steps: []step{
				{attempt: 1, wantStatus: service.ItemUploadStatusCompleted},
				{attempt: 2, wantStatus: service.ItemUploadStatusCompleted},
			},
			wantItems: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			queries := db.New(pool)
			uploads := appstore.NewItemUploadStore(queries)
			photos := newIntegrationMemoryPhotoStorage()
			analyzer := &flakyImageDescriber{fails: tt.aiFails}
			svc := service.NewItemService(service.NewItemServiceInput{
				Objects: appstore.NewUploadObjectStore(pool),
				Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)), Queries: queries,
				Transactions: appstore.NewItemTransactions(pool), Uploads: uploads,
				Images: service.ItemImagePipeline{Storage: photos, BackgroundRemover: integrationBgRemover{}},
				AI:     service.ItemAI{Analyzer: analyzer},
			})
			processor := &jobprocessors.AnalyzeUpload{Svc: svc}
			userID := createProcessorUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			jobID := createProcessorJob(t, ctx, queries, userID, service.ItemAnalyzeUploadJobKind, "shirt.png")
			image := tt.image
			if image == nil {
				image = mustCreateProcessorTestPNG(t)
			}
			require.NoError(t, photos.UploadImage(ctx, userID, image, "items/source.png", "image/png"))
			args := mustJSON(t, jobpayloads.AnalyzeUploadJob{JobID: jobID, SourceImageKey: "items/source.png", SourceFilename: "shirt.png"})

			for _, s := range tt.steps {
				attemptCtx := service.ContextWithJobAttempt(ctx, service.JobAttempt{Attempt: s.attempt, MaxAttempts: 5})
				err := processor.Process(attemptCtx, args)

				var cancelErr *rivertype.JobCancelError
				require.Equal(t, s.wantCancel, errors.As(err, &cancelErr), "attempt %d: %v", s.attempt, err)
				refreshed, getErr := svc.GetItemUpload(ctx, userID, jobID)
				require.NoError(t, getErr)
				require.Equal(t, s.wantStatus, refreshed.Status, "attempt %d", s.attempt)
				require.Equal(t, s.wantError, refreshed.ErrorMessage, "attempt %d", s.attempt)
				listed, listErr := svc.ListRecentItemUploads(ctx, userID, 5)
				require.NoError(t, listErr)
				require.Equal(t, refreshed.Status, listed[0].Status, "feed and refresh read the same outcome")
			}

			items, err := svc.ListItems(ctx)
			require.NoError(t, err)
			require.Len(t, items, tt.wantItems)
		})
	}
}

func TestIntegrationUploadOutcomeCannotOverwriteCommittedResult(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	uploads := appstore.NewItemUploadStore(queries)
	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobID := createProcessorJob(t, ctx, queries, userID, service.ItemAnalyzeUploadJobKind, "shirt.png")
	require.NoError(t, uploads.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: jobID, Result: []byte(`{"created_item_id":"x"}`)}))

	for _, status := range []string{service.JobStatusRetrying, service.JobStatusFailed, service.JobStatusNeedsHelp} {
		err := uploads.MarkJobOutcome(ctx, service.MarkJobOutcomeInput{ID: jobID, Status: status, Message: "late"})

		require.ErrorIs(t, err, service.ErrNotFound, status)
	}
	require.Equal(t, string(db.JobStatusCompleted), fetchProcessorJob(t, ctx, pool, jobID).Status)
}

func TestIntegrationNeedsHelpImportConcurrentRetry(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	ctx, input := queueTestJob(t, pool)
	q := db.New(pool)
	uploads := appstore.NewItemUploadStore(q)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	svc := service.NewProductImportService(service.NewProductImportServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Scraper:      fakeScraper{err: fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageBlocked)},
		Photos:       newIntegrationMemoryPhotoStorage(),
		Materials:    q,
		Transactions: appstore.NewItemTransactions(pool),
		Jobs:         uploads,
		Dispatcher:   jobprocessors.NewJobEnqueuer(pool, queue),
	})
	queued, err := svc.QueueImports(ctx, input.UserID, service.QueueImportsInput{Links: []string{"https://shop.example/blocked"}})
	require.NoError(t, err)
	original := queued[0].ID
	err = (&jobprocessors.ImportLink{Svc: svc}).Process(
		service.ContextWithJobAttempt(ctx, service.JobAttempt{Attempt: 1, MaxAttempts: 3}),
		mustJSON(t, jobpayloads.ImportLinkJob{JobID: original, SourceURL: "https://shop.example/blocked"}),
	)
	var cancelErr *rivertype.JobCancelError
	require.ErrorAs(t, err, &cancelErr)
	blocked, err := uploads.GetJob(ctx, input.UserID, original)
	require.NoError(t, err)
	require.Equal(t, service.JobStatusNeedsHelp, blocked.Status)

	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := svc.RetryImport(ctx, input.UserID, service.RetryImportInput{JobID: original, PageHTML: "<html></html>"})
			results <- err
		}()
	}
	errs := []error{<-results, <-results}

	require.Equal(t, 1, countNil(errs), "exactly one retry wins: %v", errs)
	for _, err := range errs {
		if err != nil {
			require.ErrorIs(t, err, service.ErrImportNotRetryable)
		}
	}
	all, err := uploads.ListRecentJobsByKind(ctx, input.UserID, service.ItemImportLinkJobKind, 10)
	require.NoError(t, err)
	require.Len(t, all, 2, "the old attempt is kept for diagnosis next to one replacement")
	old, err := uploads.GetJob(ctx, input.UserID, original)
	require.NoError(t, err)
	require.Equal(t, service.JobStatusNeedsHelp, old.Status)
}

func countNil(errs []error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}

type flakyImageDescriber struct {
	fails int32
	calls atomic.Int32
}

func (d *flakyImageDescriber) AnalyzeImage(ctx context.Context, img string) (ai.AnalyzeResult, error) {
	if d.calls.Add(1) <= d.fails {
		return ai.AnalyzeResult{}, errors.New("openai: 503")
	}
	return integrationImageDescriber{}.AnalyzeImage(ctx, img)
}
