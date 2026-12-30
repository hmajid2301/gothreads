package service_test

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitUploadObjectCleanerRunOnce(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	deleteErr := errors.New("s3 down")
	tests := []struct {
		name        string
		work        string
		settled     service.UploadObjectState
		expired     bool
		inUse       bool
		deleteErr   error
		wantDelete  bool
		wantMarked  bool
		wantFailure bool
	}{
		{name: "claimed key is deleted then marked", work: "delete", wantDelete: true, wantMarked: true},
		{name: "claimed key a row uses again is kept", work: "delete", inUse: true},
		{name: "failed delete is recorded and retried later", work: "delete", deleteErr: deleteErr, wantDelete: true, wantFailure: true},
		{name: "orphan claimed is deleted", work: "orphan", settled: service.UploadObjectClaimedForDelete, wantDelete: true, wantMarked: true},
		{name: "orphan still used by an item is adopted, not deleted", work: "orphan", settled: service.UploadObjectAdopted},
		{name: "orphan no longer eligible is skipped", work: "orphan"},
		{name: "expired original is claimed and deleted", work: "expired_original", expired: true, wantDelete: true, wantMarked: true},
		{name: "original retried before expiry is skipped", work: "expired_original"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockUploadObjectCleanerStore(t)
			objects := mocks.NewMockImageStorage(t)
			cleaner, err := service.NewUploadObjectCleaner(service.NewUploadObjectCleanerInput{
				Store: store, Objects: objects, Logger: slog.New(slog.DiscardHandler), Meter: noop.NewMeterProvider().Meter("test"),
			})
			require.NoError(t, err)
			key := "items/u/candidate.png"

			store.EXPECT().ListUploadObjectWork(mock.Anything, int32(100)).
				Return([]service.UploadObjectWork{{Key: key, UserID: userID, Work: tt.work}}, nil).Once()
			if tt.work == "orphan" {
				store.EXPECT().SettleOrphanUploadCandidate(mock.Anything, key).Return(tt.settled, nil)
			}
			if tt.work == "expired_original" {
				store.EXPECT().ClaimExpiredUploadOriginal(mock.Anything, key).Return(tt.expired, nil)
			}
			if tt.wantDelete || tt.inUse {
				store.EXPECT().SpareReferencedUploadObject(mock.Anything, key).Return(tt.inUse, nil)
			}
			if tt.wantDelete {
				objects.EXPECT().DeleteImage(mock.Anything, key).Return(tt.deleteErr)
			}
			if tt.wantMarked {
				store.EXPECT().MarkUploadObjectDeleted(mock.Anything, key).Return(nil)
			}
			if tt.wantFailure {
				store.EXPECT().RecordUploadObjectDeleteFailure(mock.Anything, key, tt.deleteErr).Return(nil)
			}

			err = cleaner.RunOnce(t.Context())

			if tt.wantFailure {
				assert.ErrorIs(t, err, deleteErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
