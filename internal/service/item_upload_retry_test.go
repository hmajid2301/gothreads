package service_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
)

func TestUnitRetryUpload(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	state := jobpayloads.AnalyzeUploadState{
		BatchID: uuid.Must(uuid.NewV7()).String(), SourceFilename: "shirt.png", SourceImageKey: "items/u/source.png",
		SourceContentType: "image/png", OutfitID: outfitID.String(), KeepBackground: true, CategoryHint: "Tops",
	}
	failed := service.JobSnapshot{ID: jobID, Kind: service.ItemAnalyzeUploadJobKind, Label: "shirt.png", Status: service.JobStatusFailed, Payload: mustMarshal(t, state)}
	retried := failed
	retried.Payload = mustMarshal(t, jobpayloads.AnalyzeUploadState{SourceImageKey: "k", RetriedAs: "x"})

	tests := []struct {
		name       string
		job        service.JobSnapshot
		getErr     error
		enqueueErr error
		recheck    *service.JobSnapshot
		wantErr    error
	}{
		{name: "failed upload is queued again with the same photo and context", job: failed},
		{name: "needs help upload can retry", job: func() service.JobSnapshot { j := failed; j.Status = service.JobStatusNeedsHelp; return j }()},
		{name: "running upload cannot retry", job: func() service.JobSnapshot { j := failed; j.Status = service.JobStatusRetrying; return j }(), wantErr: service.ErrUploadNotRetryable},
		{name: "operator flagged upload cannot retry", job: func() service.JobSnapshot { j := failed; j.NeedsOperator = true; return j }(), wantErr: service.ErrUploadNotRetryable},
		{name: "already retried upload cannot retry", job: retried, wantErr: service.ErrUploadNotRetryable},
		{name: "import job is not a photo upload", job: func() service.JobSnapshot { j := failed; j.Kind = service.ItemImportLinkJobKind; return j }(), wantErr: service.ErrNotFound},
		{name: "expired photo asks for a new upload", job: failed, enqueueErr: service.ErrUploadPhotoGone, wantErr: service.ErrUploadPhotoGone},
		{name: "losing a concurrent retry reports not retryable", job: failed, enqueueErr: service.ErrUploadPhotoGone, recheck: &retried, wantErr: service.ErrUploadNotRetryable},
		{name: "missing job", getErr: service.ErrNotFound, wantErr: service.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, uploads, _, _, _, jobs := newTestItemService(t)
			uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(tt.job, tt.getErr).Once()
			if tt.enqueueErr != nil {
				recheck := tt.job
				if tt.recheck != nil {
					recheck = *tt.recheck
				}
				uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(recheck, nil).Once()
			}
			reaches := tt.getErr == nil && (tt.wantErr == nil || tt.enqueueErr != nil)
			if reaches {
				jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(in service.EnqueueAnalyzeUploadInput) bool {
					var got jobpayloads.AnalyzeUploadState
					require.NoError(t, json.Unmarshal(in.Job.Payload, &got))
					return in.Replaces == jobID && in.AdoptSource && in.SourceImageKey == state.SourceImageKey &&
						in.KeepBackground && in.CategoryHint == "Tops" && *in.OutfitID == outfitID && got == state
				})).Return(service.JobSnapshot{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemAnalyzeUploadJobKind, Status: service.JobStatusQueued}, tt.enqueueErr)
			}

			upload, err := svc.RetryUpload(t.Context(), service.RetryUploadInput{UserID: userID, JobID: jobID})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, service.ItemUploadStatusQueued, upload.Status)
		})
	}
}

func TestUnitReuploadPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	state := jobpayloads.AnalyzeUploadState{BatchID: uuid.Must(uuid.NewV7()).String(), SourceFilename: "old.png", CategoryHint: "Shoes"}
	failed := service.JobSnapshot{ID: jobID, Kind: service.ItemAnalyzeUploadJobKind, Status: service.JobStatusFailed, Payload: mustMarshal(t, state)}
	storeErr := errors.New("garage down")

	tests := []struct {
		name       string
		putErr     error
		enqueueErr error
		wantErr    error
		wantDelete bool
	}{
		{name: "new photo replaces the failed upload"},
		{name: "storage failure leaves the old upload retryable", putErr: storeErr, wantErr: storeErr},
		{name: "lost race deletes the new photo", enqueueErr: service.ErrUploadNotRetryable, wantErr: service.ErrUploadNotRetryable, wantDelete: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, uploads, photos, _, _, jobs := newTestItemService(t)
			uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(failed, nil)
			photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(tt.putErr)
			if tt.putErr == nil {
				jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(in service.EnqueueAnalyzeUploadInput) bool {
					return in.Replaces == jobID && !in.AdoptSource && in.SourceFilename == "new.png" && in.CategoryHint == "Shoes"
				})).Return(service.JobSnapshot{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemAnalyzeUploadJobKind, Status: service.JobStatusQueued}, tt.enqueueErr)
			}
			if tt.wantDelete {
				photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(nil)
			}

			_, err := svc.ReuploadPhoto(t.Context(), service.ReuploadPhotoInput{
				UserID: userID, JobID: jobID, File: service.UploadFileInput{Filename: "new.png", ImageData: testPNG},
			})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
