package service_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitItemService_AddItemPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	storeErr := errors.New("garage down")

	tests := []struct {
		name           string
		data           []byte
		missing        bool
		full           bool
		stored         int
		pending        int
		listErr        error
		keepBackground bool
		makeCover      bool
		putErr         error
		enqueueErr     error
		wantErr        error
		wantStatus     service.ItemUploadStatus
	}{
		{name: "stores the original and queues one photo job", wantStatus: service.ItemUploadStatusQueued},
		{name: "keep background and make cover travel with the job", keepBackground: true, makeCover: true, wantStatus: service.ItemUploadStatusQueued},
		{name: "missing item", missing: true, wantErr: service.ErrItemNotFound},
		{name: "item at the photo limit queues nothing", full: true, wantErr: service.ErrItemPhotoLimit},
		{name: "queued photos count toward the limit", stored: 3, pending: service.MaxItemPhotos - 3, wantErr: service.ErrItemPhotoLimit},
		{name: "room left after counting queued photos is used", stored: 3, pending: service.MaxItemPhotos - 4, wantStatus: service.ItemUploadStatusQueued},
		{name: "failure to count queued photos queues nothing", listErr: storeErr, wantErr: storeErr},
		{name: "too many pixels is rejected before storing anything", data: gothreadstest.PNGHeader(30000, 30000), wantErr: imageprocessing.ErrTooManyPixels},
		{name: "unreadable bytes are rejected before storing anything", data: []byte("not an image"), wantErr: imageprocessing.ErrUnreadable},
		{name: "storage failure records a failed upload for the dock", putErr: storeErr, wantStatus: service.ItemUploadStatusFailed},
		{name: "enqueue failure deletes the original and records a failed upload", enqueueErr: storeErr, wantStatus: service.ItemUploadStatusFailed},
		{name: "unknown commit outcome is returned as is", enqueueErr: service.ErrJobDispatchCommitUnknown, wantErr: service.ErrJobDispatchCommitUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, uploads, photos, _, _, jobs := newTestItemService(t)
			data := testPNG
			if tt.data != nil {
				data = tt.data
			}
			switch {
			case tt.data != nil:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, nil)
				expectPendingPhotoJobs(uploads, userID, itemID, 0)
			case tt.missing:
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)
			case tt.full:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, make([]db.ListItemPhotosRow, service.MaxItemPhotos))
			case tt.listErr != nil:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, nil)
				uploads.EXPECT().ListRecentJobsByKinds(mock.Anything, userID, []string{service.ItemPhotoJobKind}, mock.Anything).Return(nil, tt.listErr)
			case tt.pending > 0 && tt.wantErr != nil:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, make([]db.ListItemPhotosRow, tt.stored))
				expectPendingPhotoJobs(uploads, userID, itemID, tt.pending)
			default:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, Name: "Navy Oxford Shirt"}, make([]db.ListItemPhotosRow, tt.stored))
				expectPendingPhotoJobs(uploads, userID, itemID, tt.pending)
				var sourceKey string
				photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.MatchedBy(func(key string) bool {
					sourceKey = key
					return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && strings.HasSuffix(key, ".png")
				}), "image/png").Return(tt.putErr)
				if tt.putErr == nil {
					jobs.EXPECT().EnqueueItemPhoto(mock.Anything, mock.MatchedBy(func(in service.EnqueueItemPhotoInput) bool {
						state, err := jobpayloads.UnmarshalItemPhotoState(in.Job.Payload)
						require.NoError(t, err)
						return in.Job.UserID == userID && in.Job.Kind == service.ItemPhotoJobKind && in.Job.Label == "back.png" &&
							in.ItemID == itemID && in.SourceImageKey == sourceKey && in.KeepBackground == tt.keepBackground && in.MakeCover == tt.makeCover &&
							state == jobpayloads.ItemPhotoState{
								ItemID: itemID.String(), ItemName: "Navy Oxford Shirt", SourceFilename: "back.png", SourceImageKey: sourceKey,
								SourceContentType: "image/png", KeepBackground: tt.keepBackground, MakeCover: tt.makeCover,
							}
					})).Return(service.JobSnapshot{ID: jobID, Kind: service.ItemPhotoJobKind, Status: service.JobStatusQueued}, tt.enqueueErr)
				}
				if tt.enqueueErr != nil && !errors.Is(tt.enqueueErr, service.ErrJobDispatchCommitUnknown) {
					photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(nil)
				}
				if tt.wantStatus == service.ItemUploadStatusFailed {
					uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
						return in.Kind == service.ItemPhotoJobKind && in.Status == service.JobStatusFailed && in.FailureConfirmed && in.ErrorMessage != ""
					})).Return(service.JobSnapshot{ID: jobID, Kind: service.ItemPhotoJobKind, Status: service.JobStatusFailed}, nil)
				}
			}

			got, err := svc.AddItemPhoto(t.Context(), service.AddItemPhotoInput{
				UserID: userID, ItemID: itemID, Filename: "back.png", ImageData: data, KeepBackground: tt.keepBackground, MakeCover: tt.makeCover,
			})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, jobID, got.ID)
			assert.Equal(t, tt.wantStatus, got.Status)
		})
	}
}

func TestUnitItemService_ProcessItemPhoto(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	lastTry := service.JobAttempt{Attempt: 5, MaxAttempts: 5}
	earlyTry := service.JobAttempt{Attempt: 1, MaxAttempts: 5}
	dbErr := errors.New("db down")

	tests := []struct {
		name           string
		completed      bool
		image          []byte
		keepBackground bool
		makeCover      bool
		rembgErr       error
		completeErr    error
		becameCover    bool
		attempt        service.JobAttempt
		wantStatus     string
		wantMessage    string
		wantPermanent  bool
		wantReason     service.ImportFailReason
	}{
		{name: "removes the background and saves the photo", image: testPNG, attempt: lastTry},
		{name: "keep background skips rembg", image: testPNG, keepBackground: true, attempt: lastTry},
		{name: "make cover is passed to the store and re-embeds the item", image: testPNG, makeCover: true, becameCover: true, attempt: lastTry},
		{name: "rembg failure keeps the original photo", image: testPNG, rembgErr: errors.New("rembg down"), attempt: lastTry},
		{name: "already completed job does nothing", completed: true, attempt: lastTry},
		{
			name: "unreadable photo fails without retrying", image: []byte("not an image"), attempt: earlyTry,
			wantStatus: service.JobStatusFailed, wantMessage: "Couldn't read that photo. Try a JPG, PNG or WebP.", wantPermanent: true,
		},
		{
			name: "photo limit fails without retrying", image: testPNG, completeErr: service.ErrItemPhotoLimit, attempt: earlyTry,
			wantStatus: service.JobStatusFailed, wantMessage: "This item already has the maximum number of photos.", wantPermanent: true,
			wantReason: service.ItemPhotoFailLimit,
		},
		{
			name: "deleted item fails without retrying", image: testPNG, completeErr: service.ErrItemNotFound, attempt: earlyTry,
			wantStatus: service.JobStatusFailed, wantMessage: "This item was deleted.", wantPermanent: true,
			wantReason: service.ItemPhotoFailItemDeleted,
		},
		{name: "a missing job row is not reported as a deleted item", image: testPNG, completeErr: service.ErrNotFound, attempt: earlyTry, wantStatus: service.JobStatusRetrying},
		{name: "store failure retries while attempts remain", image: testPNG, completeErr: dbErr, attempt: earlyTry, wantStatus: service.JobStatusRetrying},
		{
			name: "store failure fails on the last attempt", image: testPNG, completeErr: dbErr, attempt: lastTry,
			wantStatus: service.JobStatusFailed, wantMessage: "Couldn't add this photo. Try again in a moment.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			ctx = service.ContextWithJobAttempt(ctx, tt.attempt)
			isPhotoKey := mock.MatchedBy(func(key string) bool {
				return strings.HasPrefix(key, fmt.Sprintf("items/%s/photos/%s/", userID, itemID))
			})
			svc, store, uploads, photos, rembg, _, _ := newTestItemService(t)
			if tt.completed {
				uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID, Status: service.JobStatusCompleted}, nil)
			} else {
				uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
				uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
				photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(tt.image, "image/png", nil)
			}
			readable := !tt.completed && string(tt.image) != "not an image"
			if readable {
				wantType := "image/png"
				if !tt.keepBackground {
					rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), tt.rembgErr)
				}
				backgroundKept := tt.keepBackground || tt.rembgErr != nil
				isUploaded := mock.MatchedBy(func(data []byte) bool {
					return bytes.Equal(data, []byte("clean")) != backgroundKept
				})
				store.transactions.EXPECT().RecordReplacementImage(mock.Anything, isPhotoKey).Return(nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, isUploaded, isPhotoKey, wantType).Return(nil)
				store.transactions.EXPECT().CompleteItemPhotoJob(mock.Anything, mock.MatchedBy(func(in service.CompleteItemPhotoJobInput) bool {
					return in.JobID == jobID && in.UserID == userID && in.ItemID == itemID && in.MakeCover == tt.makeCover &&
						in.BackgroundKept == backgroundKept && in.MaxPhotos == service.MaxItemPhotos && strings.HasPrefix(in.UploadKey, fmt.Sprintf("items/%s/photos/%s/", userID, itemID))
				})).Return(service.CompleteItemPhotoJobResult{Photo: service.ItemPhoto{ID: photoID}, BecameCover: tt.becameCover}, tt.completeErr)
			}
			if tt.wantStatus != "" {
				uploads.EXPECT().MarkJobOutcome(mock.Anything, service.MarkJobOutcomeInput{ID: jobID, Status: tt.wantStatus, Message: tt.wantMessage}).Return(nil)
			}
			if tt.wantReason != "" {
				uploads.EXPECT().UpdateJobPayload(mock.Anything, jobID, fmt.Appendf(nil, `{"fail_reason":%q}`, tt.wantReason)).Return(nil)
			}

			got, err := svc.ProcessItemPhoto(ctx, service.ProcessItemPhotoInput{
				JobID: jobID, ItemID: itemID, SourceImageKey: "items/source.png", KeepBackground: tt.keepBackground, MakeCover: tt.makeCover,
			})

			if tt.wantStatus != "" {
				require.Error(t, err)
				assert.Equal(t, tt.wantPermanent, errors.Is(err, service.ErrJobPermanent))
				return
			}
			require.NoError(t, err)
			if !tt.completed {
				assert.Equal(t, photoID, got.ID)
			}
		})
	}
}

func TestUnitItemService_CountPendingItemPhotos(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())
	job := func(item uuid.UUID, status string) service.JobSnapshot {
		return service.JobSnapshot{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemPhotoJobKind, Status: status, Payload: fmt.Appendf(nil, `{"item_id":%q}`, item)}
	}
	stuck := func(j service.JobSnapshot) service.JobSnapshot {
		j.NeedsOperator = true
		return j
	}

	tests := []struct {
		name string
		jobs []service.JobSnapshot
		want int
	}{
		{name: "no jobs", want: 0},
		{
			name: "counts queued, processing and retrying photos of this item only",
			jobs: []service.JobSnapshot{
				job(itemID, service.JobStatusQueued), job(itemID, service.JobStatusProcessing), job(itemID, service.JobStatusRetrying),
				job(itemID, service.JobStatusCompleted), job(itemID, service.JobStatusFailed), job(other, service.JobStatusQueued),
			},
			want: 3,
		},
		{
			name: "jobs waiting for an operator don't count",
			jobs: []service.JobSnapshot{job(itemID, service.JobStatusQueued), stuck(job(itemID, service.JobStatusProcessing))},
			want: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, uploads, _, _, _, _ := newTestItemService(t)
			uploads.EXPECT().ListRecentJobsByKinds(mock.Anything, userID, []string{service.ItemPhotoJobKind}, mock.Anything).Return(tt.jobs, nil)

			got, err := svc.CountPendingItemPhotos(t.Context(), userID, itemID)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_DeleteItemPhoto(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	params := service.DeleteItemPhotoInput{ItemID: itemID, PhotoID: photoID}
	dbErr := errors.New("db down")
	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "retires photo in the store transaction"},
		{name: "missing photo", storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "store failure", storeErr: dbErr, wantErr: dbErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.transactions.EXPECT().DeleteItemPhoto(mock.Anything, params).Return(tt.storeErr)

			err := svc.DeleteItemPhoto(t.Context(), itemID, photoID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_SetItemPhotoAsCover(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "swaps"},
		{name: "missing photo", storeErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().SwapItemPhotoWithCover(mock.Anything, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}).Return("", tt.storeErr)

			err := svc.SetItemPhotoAsCover(t.Context(), itemID, photoID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func expectPendingPhotoJobs(uploads *mocks.MockItemUploadStore, userID, itemID uuid.UUID, n int) {
	jobs := make([]service.JobSnapshot, n)
	for i := range jobs {
		jobs[i] = service.JobSnapshot{
			ID: uuid.Must(uuid.NewV7()), Kind: service.ItemPhotoJobKind, Status: service.JobStatusQueued,
			Payload: fmt.Appendf(nil, `{"item_id":%q}`, itemID),
		}
	}
	uploads.EXPECT().ListRecentJobsByKinds(mock.Anything, userID, []string{service.ItemPhotoJobKind}, mock.Anything).Return(jobs, nil).Once()
}
