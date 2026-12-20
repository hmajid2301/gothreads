package processors_test

import (
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
)

func TestIntegrationPhotoRetry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(t *testing.T, env *ownershipEnv, up ownershipUpload)
	}{
		{
			name: "retry reuses the kept photo and completes one draft",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				require.True(t, env.upload1(t, up).PhotoRetryable)

				retry, err := env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})
				require.NoError(t, err)

				require.Equal(t, service.ItemUploadStatusQueued, retry.Status)
				require.True(t, env.upload1(t, up).RetriedAs)
				require.False(t, env.upload1(t, up).PhotoRetryable)
				require.Equal(t, retry.ID, env.owner(t, up.source), "the replacement owns the original")
				replacement := ownershipUpload{jobID: retry.ID, source: up.source}
				require.NoError(t, env.process(t, replacement, 1))
				env.clean(t)
				env.requireDraftWithPhoto(t, replacement)
			},
		},
		{
			name: "concurrent retries queue exactly one replacement",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				var wg sync.WaitGroup
				errs := make([]error, 2)
				for i := range errs {
					wg.Go(func() {
						_, errs[i] = env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})
					})
				}
				wg.Wait()

				require.Equal(t, 1, countNil(errs), "%v", errs)
				for _, err := range errs {
					if err != nil {
						require.ErrorIs(t, err, service.ErrUploadNotRetryable)
					}
				}
				require.Equal(t, 2, env.photoJobs(t))
			},
		},
		{
			name: "expired photo is deleted and asks for a new upload",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 8*24*time.Hour)
				require.False(t, env.upload1(t, up).PhotoRetryable)

				env.clean(t)

				require.Equal(t, "deleted", env.state(t, up.source))
				require.False(t, env.exists(t, up.source))
				_, err := env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})
				require.ErrorIs(t, err, service.ErrUploadPhotoGone)
				require.Equal(t, 1, env.photoJobs(t), "a refused retry leaves no replacement job")
				require.False(t, env.upload1(t, up).RetriedAs, "a refused retry leaves the old row usable for a new upload")
			},
		},
		{
			name: "photo younger than seven days is kept",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 6*24*time.Hour)

				env.clean(t)

				require.Equal(t, "owned", env.state(t, up.source))
				require.True(t, env.exists(t, up.source))
				require.True(t, env.upload1(t, up).PhotoRetryable)
				work, err := env.objects.ListUploadObjectWork(env.ctx, 100)
				require.NoError(t, err)
				require.NotContains(t, work, service.UploadObjectWork{Key: up.source, UserID: env.userID, Work: "expired_original"})
			},
		},
		{
			name: "retry that wins the race keeps the photo from expiry",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				_, err := env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})
				require.NoError(t, err)
				env.age(t, up, 8*24*time.Hour)

				claimed, err := env.objects.ClaimExpiredUploadOriginal(env.ctx, up.source)
				require.NoError(t, err)

				require.False(t, claimed)
				require.Equal(t, "owned", env.state(t, up.source))
				require.True(t, env.exists(t, up.source))
			},
		},
		{
			name: "expiry that wins the race refuses the retry",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 8*24*time.Hour)
				claimed, err := env.objects.ClaimExpiredUploadOriginal(env.ctx, up.source)
				require.NoError(t, err)
				require.True(t, claimed)

				_, err = env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})

				require.ErrorIs(t, err, service.ErrUploadPhotoGone)
				require.Equal(t, "claimed_for_delete", env.state(t, up.source))
				require.Equal(t, 1, env.photoJobs(t))
			},
		},
		{
			name: "expiry racing retry has exactly one winner",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 7*24*time.Hour-time.Second)
				time.Sleep(1100 * time.Millisecond)

				var wg sync.WaitGroup
				var retryErr, claimErr error
				var claimed bool
				wg.Go(func() {
					_, retryErr = env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})
				})
				wg.Go(func() { claimed, claimErr = env.objects.ClaimExpiredUploadOriginal(env.ctx, up.source) })
				wg.Wait()

				require.NoError(t, claimErr)
				require.NotEqual(t, claimed, retryErr == nil, "retry=%v claimed=%v", retryErr, claimed)
				if claimed {
					require.ErrorIs(t, retryErr, service.ErrUploadPhotoGone)
					require.Equal(t, "claimed_for_delete", env.state(t, up.source))
					return
				}
				require.Equal(t, "owned", env.state(t, up.source))
			},
		},
		{
			name: "upload the photo again replaces the row and keeps its context",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 8*24*time.Hour)
				env.clean(t)

				again, err := env.svc.ReuploadPhoto(env.ctx, service.ReuploadPhotoInput{
					UserID: env.userID, JobID: up.jobID, File: service.UploadFileInput{Filename: "shirt-again.png", ImageData: mustCreateProcessorTestPNG(t)},
				})
				require.NoError(t, err)

				require.True(t, env.upload1(t, up).RetriedAs)
				newState := env.state1(t, again.ID)
				require.Equal(t, env.state1(t, up.jobID).BatchID, newState.BatchID)
				require.Equal(t, "owned", env.state(t, newState.SourceImageKey))
				replacement := ownershipUpload{jobID: again.ID, source: newState.SourceImageKey}
				require.NoError(t, env.process(t, replacement, 1))
				env.clean(t)
				env.requireDraftWithPhoto(t, replacement)
			},
		},
		{
			name: "photo already claimed cannot be adopted by retry",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `UPDATE upload_objects SET state = 'claimed_for_delete' WHERE key = $1`, up.source)
				require.NoError(t, err)

				_, err = env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})

				require.ErrorIs(t, err, service.ErrUploadPhotoGone)
				require.Equal(t, up.jobID, env.owner(t, up.source))
				require.Equal(t, 1, env.photoJobs(t))
			},
		},
		{
			name: "expired photo not yet cleaned cannot be adopted by retry",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 8*24*time.Hour)

				_, err := env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})

				require.ErrorIs(t, err, service.ErrUploadPhotoGone)
				require.Equal(t, "owned", env.state(t, up.source))
				require.Equal(t, up.jobID, env.owner(t, up.source))
			},
		},
		{
			name: "cleaner leaves a photo that a retry adopted after listing",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				env.age(t, up, 8*24*time.Hour)
				work, err := env.objects.ListUploadObjectWork(env.ctx, 100)
				require.NoError(t, err)
				require.Contains(t, work, service.UploadObjectWork{Key: up.source, UserID: env.userID, Work: "expired_original"})
				_, err = gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `UPDATE jobs SET updated_at = now() WHERE id = $1`, up.jobID)
				require.NoError(t, err)

				env.clean(t)

				require.Equal(t, "owned", env.state(t, up.source))
				require.True(t, env.exists(t, up.source))
			},
		},
		{
			name: "legacy failed job without a recorded photo asks for a new upload",
			run: func(t *testing.T, env *ownershipEnv, up ownershipUpload) {
				_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(), `DELETE FROM upload_objects WHERE key = $1`, up.source)
				require.NoError(t, err)

				require.False(t, env.upload1(t, up).PhotoRetryable)
				_, err = env.svc.RetryUpload(env.ctx, service.RetryUploadInput{UserID: env.userID, JobID: up.jobID})
				require.ErrorIs(t, err, service.ErrUploadPhotoGone)
				require.True(t, env.exists(t, up.source), "an untracked legacy key is never deleted")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			up := env.upload(t)
			env.fail(t, up)

			tt.run(t, env, up)
		})
	}
}

func TestIntegrationUploadOriginalExpiryOnlyForSettledJobs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		status    string
		wantState string
	}{
		{name: "old queued job keeps its photo", status: "queued", wantState: "owned"},
		{name: "old processing job keeps its photo", status: "processing", wantState: "owned"},
		{name: "old retrying job keeps its photo", status: "retrying", wantState: "owned"},
		{name: "old needs help job expires", status: "needs_help", wantState: "deleted"},
		{name: "old failed job expires", status: "failed", wantState: "deleted"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			up := env.upload(t)
			_, err := gothreadstest.OwnerPool(t, env.pool).Exec(t.Context(),
				`UPDATE jobs SET status = $2::job_status, updated_at = now() - interval '30 days' WHERE id = $1`, up.jobID, tt.status)
			require.NoError(t, err)

			env.clean(t)

			require.Equal(t, tt.wantState, env.state(t, up.source))
			require.Equal(t, tt.wantState != "deleted", env.exists(t, up.source))
		})
	}
}

func (e *ownershipEnv) fail(t *testing.T, up ownershipUpload) {
	t.Helper()
	_, err := gothreadstest.OwnerPool(t, e.pool).Exec(t.Context(),
		`UPDATE jobs SET status = 'failed', failure_confirmed = true, error_message = 'AI couldn''t tag this photo.' WHERE id = $1`, up.jobID)
	require.NoError(t, err)
}

func (e *ownershipEnv) age(t *testing.T, up ownershipUpload, by time.Duration) {
	t.Helper()
	_, err := gothreadstest.OwnerPool(t, e.pool).Exec(t.Context(),
		`UPDATE jobs SET updated_at = now() - make_interval(secs => $2) WHERE id = $1`, up.jobID, by.Seconds())
	require.NoError(t, err)
}

func (e *ownershipEnv) upload1(t *testing.T, up ownershipUpload) service.ItemUpload {
	t.Helper()
	upload, err := e.svc.GetItemUpload(e.ctx, e.userID, up.jobID)
	require.NoError(t, err)
	listed, err := e.svc.ListRecentItemUploads(e.ctx, e.userID, 10)
	require.NoError(t, err)
	for _, l := range listed {
		if l.ID == up.jobID {
			require.Equal(t, upload.PhotoRetryable, l.PhotoRetryable, "feed and refresh agree")
		}
	}
	return upload
}

func (e *ownershipEnv) state1(t *testing.T, jobID uuid.UUID) jobpayloads.AnalyzeUploadState {
	t.Helper()
	state, err := jobpayloads.UnmarshalAnalyzeUploadState(e.jobByID(t, jobID).Payload)
	require.NoError(t, err)
	return state
}

func (e *ownershipEnv) owner(t *testing.T, key string) uuid.UUID {
	t.Helper()
	var jobID uuid.UUID
	require.NoError(t, e.pool.QueryRow(e.ctx, `SELECT job_id FROM upload_objects WHERE key = $1`, key).Scan(&jobID))
	return jobID
}

func (e *ownershipEnv) photoJobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, e.pool.QueryRow(e.ctx, `SELECT count(*) FROM jobs WHERE kind = $1`, service.ItemAnalyzeUploadJobKind).Scan(&n))
	return n
}
