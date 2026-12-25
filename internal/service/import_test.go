package service_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitImportService_Stage(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		data      []byte
		wantStage bool
	}{
		{name: "valid zip is staged in S3", data: v4Zip(t), wantStage: true},
		{name: "invalid zip gets a summary but isn't staged", data: zipOf(t, map[string][]byte{"../x": []byte("x")})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImportStore(t)
			objects := mocks.NewMockImportObjects(t)
			if tt.wantStage {
				objects.EXPECT().PutFile(mock.Anything, mock.MatchedBy(func(key string) bool {
					return strings.HasPrefix(key, fmt.Sprintf("imports/%s/", userID)) && strings.HasSuffix(key, ".zip")
				}), mock.Anything, "application/zip").Return(nil)
			}
			store.EXPECT().CreateImport(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.CreateImportInput) (service.Import, error) {
				return service.Import{ID: in.ID, Status: service.ImportUploaded, ZipKey: in.ZipKey, Summary: in.Summary}, nil
			})
			svc := newImportService(store, objects, nil)

			got, err := svc.Stage(userContext(t, userID), tempFile(t, tt.data))

			require.NoError(t, err)
			assert.Equal(t, tt.wantStage, got.CanConfirm())
			if tt.wantStage {
				assert.Equal(t, fmt.Sprintf("imports/%s/%s.zip", userID, got.ID), got.ZipKey)
				assert.Equal(t, 3, got.Summary.Counts.Items)
				return
			}
			assert.Empty(t, got.ZipKey)
			assert.NotEmpty(t, got.Summary.Errors)
		})
	}
}

func TestUnitImportService_Confirm(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		imp      service.Import
		startErr error
		wantErr  error
	}{
		{name: "starts an uploaded import", imp: service.Import{ID: id, Status: service.ImportUploaded, ZipKey: "imports/x.zip"}},
		{name: "rejects an import with errors", imp: service.Import{ID: id, Status: service.ImportUploaded, ZipKey: "", Summary: service.ImportSummary{Errors: []string{"bad"}}}, wantErr: service.ErrImportNotReady},
		{name: "rejects a finished import", imp: service.Import{ID: id, Status: service.ImportDone, ZipKey: "imports/x.zip"}, wantErr: service.ErrImportNotReady},
		{name: "reports a running import", imp: service.Import{ID: id, Status: service.ImportUploaded, ZipKey: "imports/x.zip"}, startErr: service.ErrImportRunning, wantErr: service.ErrImportRunning},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImportStore(t)
			store.EXPECT().GetImport(mock.Anything, id).Return(tt.imp, nil)
			if tt.imp.CanConfirm() {
				store.EXPECT().StartImport(mock.Anything, id).Return(tt.startErr)
			}

			err := newImportService(store, mocks.NewMockImportObjects(t), nil).Confirm(t.Context(), id)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitImportService_Run(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	importID := uuid.Must(uuid.NewV7())
	zipKey := fmt.Sprintf("imports/%s/%s.zip", userID, importID)
	oldKeys := []string{"items/old/cover.jpg"}

	tests := []struct {
		name       string
		putErr     error
		replaceErr error
		wantErr    bool
	}{
		{name: "replaces the account"},
		{name: "a failed upload removes what was uploaded", putErr: assert.AnError, wantErr: true},
		{name: "a failed replace removes uploaded photos", replaceErr: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImportStore(t)
			objects := mocks.NewMockImportObjects(t)
			exporter := mocks.NewMockImportExporter(t)
			var uploaded []string
			var stages []service.ImportStep

			store.EXPECT().GetImport(mock.Anything, importID).Return(service.Import{ID: importID, Status: service.ImportRunning, ZipKey: zipKey}, nil)
			store.EXPECT().CancelUserJobs(mock.Anything, userID).Return(2, nil)
			store.EXPECT().SetImportStage(mock.Anything, importID, mock.Anything).RunAndReturn(func(_ context.Context, _ uuid.UUID, s service.ImportStep) error {
				stages = append(stages, s)
				return nil
			})
			exporter.EXPECT().Export(mock.Anything).Return(service.Export{Version: service.ExportVersion}, nil)
			objects.EXPECT().PutFile(mock.Anything, fmt.Sprintf("backups/%s/%s.zip", userID, importID), mock.Anything, "application/zip").Return(nil)
			store.EXPECT().SetImportBackup(mock.Anything, mock.MatchedBy(func(in service.SetImportBackupInput) bool {
				return in.ID == importID && time.Until(in.ExpiresAt) > 6*24*time.Hour
			})).Return(nil)
			objects.EXPECT().OpenObject(mock.Anything, zipKey).Return(io.NopCloser(bytes.NewReader(v4Zip(t))), nil)
			store.EXPECT().ImageKeys(mock.Anything).Return(oldKeys, nil)
			objects.EXPECT().PutImage(mock.Anything, mock.Anything, mock.Anything, "image/png").RunAndReturn(func(_ context.Context, key string, _ []byte, _ string) error {
				if tt.putErr != nil && len(uploaded) == 1 {
					return tt.putErr
				}
				uploaded = append(uploaded, key)
				return nil
			})

			if tt.putErr == nil {
				store.EXPECT().ReplaceAccount(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.ReplaceAccountInput) error {
					assert.Equal(t, oldKeys, in.PurgeKeys)
					assert.Equal(t, userID, in.UserID)
					require.NotNil(t, in.Export.Items[0].Image)
					assert.True(t, strings.HasPrefix(in.Export.Items[0].Image.Key, fmt.Sprintf("items/%s/", userID)), "cover gets a new key")
					assert.Nil(t, in.Export.Calendar[1].Photo)
					assert.Equal(t, []byte(pngBytes()), in.Export.Wishlist[0].Photos[0].Image.Data)
					return tt.replaceErr
				})
			}
			if tt.wantErr {
				objects.EXPECT().DeleteKeys(mock.Anything, mock.MatchedBy(func(keys []string) bool {
					return !slices.Contains(keys, zipKey)
				})).RunAndReturn(func(_ context.Context, keys []string) (int, error) {
					assert.Equal(t, uploaded, keys, "only this run's uploads are removed")
					return len(keys), nil
				})
				objects.EXPECT().DeleteKeys(mock.Anything, []string{zipKey}).Return(1, nil)
				store.EXPECT().FinishImport(mock.Anything, mock.MatchedBy(func(in service.FinishImportInput) bool {
					return in.Status == service.ImportFailed && in.ZipKey == "" && strings.Contains(in.Error, "nothing was changed")
				})).Return(nil)
			} else {
				objects.EXPECT().DeleteKeys(mock.Anything, []string{zipKey}).Return(1, nil)
				store.EXPECT().FinishImport(mock.Anything, service.FinishImportInput{ID: importID, Status: service.ImportDone, Stage: service.ImportStepDone}).Return(nil)
			}

			err := newImportService(store, objects, exporter).Run(userContext(t, userID), service.RunImportInput{UserID: userID, ImportID: importID})

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []service.ImportStep{service.ImportStepBackingUp, service.ImportStepPhotos, service.ImportStepReplacing, service.ImportStepCleaning}, stages)
			assert.Len(t, uploaded, 3, "cover, calendar and repair photos go to S3")
		})
	}
}

func TestUnitImportService_RunStopsBeforeReplacing(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	importID := uuid.Must(uuid.NewV7())
	zipKey := fmt.Sprintf("imports/%s/%s.zip", userID, importID)

	tests := []struct {
		name      string
		stageErr  error
		readErr   error
		finishErr error
	}{
		{name: "a backup read error fails the import", readErr: assert.AnError},
		{name: "an import failed by the cleaner stops", stageErr: service.ErrImportNotRunning, finishErr: service.ErrImportNotRunning},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImportStore(t)
			objects := mocks.NewMockImportObjects(t)
			exporter := mocks.NewMockImportExporter(t)
			store.EXPECT().GetImport(mock.Anything, importID).Return(service.Import{ID: importID, Status: service.ImportRunning, ZipKey: zipKey}, nil)
			store.EXPECT().CancelUserJobs(mock.Anything, userID).Return(0, nil)
			store.EXPECT().SetImportStage(mock.Anything, importID, service.ImportStepBackingUp).Return(tt.stageErr)
			if tt.stageErr == nil {
				exporter.EXPECT().Export(mock.Anything).Return(service.Export{
					Version: service.ExportVersion,
					Items:   []service.ExportItem{{ID: uuid.Must(uuid.NewV7()), Image: &service.ExportImage{Key: "items/u/cover.jpg"}}},
				}, nil)
				objects.EXPECT().GetImage(mock.Anything, "items/u/cover.jpg").Return(nil, "", tt.readErr)
			}
			store.EXPECT().FinishImport(mock.Anything, mock.MatchedBy(func(in service.FinishImportInput) bool {
				return in.Status == service.ImportFailed
			})).Return(tt.finishErr)
			objects.EXPECT().DeleteKeys(mock.Anything, []string{zipKey}).Return(1, nil)

			err := newImportService(store, objects, exporter).Run(userContext(t, userID), service.RunImportInput{UserID: userID, ImportID: importID})

			require.Error(t, err)
			if tt.readErr != nil {
				require.ErrorIs(t, err, tt.readErr)
			}
			if tt.stageErr != nil {
				require.ErrorIs(t, err, tt.stageErr)
			}
		})
	}
}

func TestUnitImportService_RunRequiresRunning(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	store := mocks.NewMockImportStore(t)
	store.EXPECT().GetImport(mock.Anything, id).Return(service.Import{ID: id, Status: service.ImportDone}, nil)

	err := newImportService(store, mocks.NewMockImportObjects(t), nil).Run(t.Context(), service.RunImportInput{ImportID: id})

	require.ErrorIs(t, err, service.ErrImportNotReady)
}

func newImportService(store service.ImportStore, objects service.ImportObjects, exporter service.ImportExporter) *service.ImportService {
	return service.NewImportService(service.NewImportServiceInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store, Objects: objects, Exporter: exporter,
	})
}

func userContext(t *testing.T, userID uuid.UUID) context.Context {
	t.Helper()
	return identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
}

func v4Zip(t *testing.T) []byte {
	t.Helper()

	png := pngBytes()
	return zipOf(t, map[string][]byte{
		"export.json": readFixture(t, "v4.json"),
		"photos/items/01890000-0000-7000-8000-000000000001/cover.jpg":                                   png,
		"photos/calendar/01890000-0000-7000-8000-000000000020.jpg":                                      png,
		"photos/repairs/01890000-0000-7000-8000-000000000060/01890000-0000-7000-8000-000000000061.jpg":  png,
		"photos/wishlist/01890000-0000-7000-8000-000000000080/01890000-0000-7000-8000-000000000082.png": png,
	})
}

func tempFile(t *testing.T, data []byte) *os.File {
	t.Helper()

	f, err := os.CreateTemp(t.TempDir(), "import-*.zip")
	require.NoError(t, err)
	_, err = f.Write(data)
	require.NoError(t, err)
	_, err = f.Seek(0, io.SeekStart)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	return f
}
