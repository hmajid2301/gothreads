package service_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitImportCleaner_RunOnce(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	stale, expired, stuck := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	rejected := uuid.Must(uuid.NewV7())

	store := mocks.NewMockImportStore(t)
	objects := mocks.NewMockImportObjects(t)
	store.EXPECT().ListImportCleanup(mock.Anything, mock.Anything).Return([]service.ImportCleanupTask{
		{ID: stale, UserID: userID, Work: service.ImportCleanupStaleUpload},
		{ID: rejected, UserID: userID, Work: service.ImportCleanupStaleUpload},
		{ID: expired, UserID: userID, Work: service.ImportCleanupExpiredBackup},
		{ID: stuck, UserID: userID, Work: service.ImportCleanupStuckRunning},
	}, nil).Once()
	store.EXPECT().GetImport(mock.Anything, stale).Return(service.Import{ID: stale, ZipKey: "imports/stale.zip"}, nil)
	store.EXPECT().GetImport(mock.Anything, rejected).Return(service.Import{ID: rejected}, nil)
	store.EXPECT().GetImport(mock.Anything, expired).Return(service.Import{ID: expired, BackupKey: "backups/old.zip"}, nil)
	objects.EXPECT().DeleteKeys(mock.Anything, []string{"imports/stale.zip"}).Return(1, nil)
	objects.EXPECT().DeleteKeys(mock.Anything, []string{"backups/old.zip"}).Return(1, nil)
	store.EXPECT().DeleteStaleImport(mock.Anything, stale).Return(nil)
	store.EXPECT().DeleteStaleImport(mock.Anything, rejected).Return(nil)
	store.EXPECT().ClearImportBackup(mock.Anything, expired).Return(nil)
	store.EXPECT().GetImport(mock.Anything, stuck).Return(service.Import{ID: stuck, ZipKey: "imports/stuck.zip"}, nil)
	store.EXPECT().FailStuckImport(mock.Anything, stuck).Return(true, nil)
	objects.EXPECT().DeleteKeys(mock.Anything, []string{"imports/stuck.zip"}).Return(1, nil)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	cleaner := service.NewImportCleaner(service.NewImportCleanerInput{
		Store: store, Objects: objects, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now },
	})

	require.NoError(t, cleaner.RunOnce(t.Context()))
	now = now.Add(30 * time.Minute)
	err := cleaner.RunOnce(t.Context())

	assert.NoError(t, err, "a second pass inside the hour does nothing")
}
