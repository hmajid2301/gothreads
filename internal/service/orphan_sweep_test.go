package service_test

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitOrphanSweepRun(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 30, 4, 15, 0, 0, time.UTC)
	old := now.Add(-8 * 24 * time.Hour)
	young := now.Add(-6 * 24 * time.Hour)
	s3Down := errors.New("garage down")

	tests := []struct {
		name        string
		delete      bool
		objects     map[string][]service.StoredObject
		referenced  []string
		recheck     []string
		deleteErr   error
		wantResult  service.OrphanSweepResult
		wantDeleted []string
		wantErr     error
	}{
		{
			name: "report mode counts old unused photos and deletes nothing",
			objects: map[string][]service.StoredObject{
				"items/":         {{Key: "items/u/used.png", Size: 10, LastModified: old}, {Key: "items/u/lost.png", Size: 20, LastModified: old}},
				"outfit-photos/": {{Key: "outfit-photos/o/lost.png", Size: 30, LastModified: old}},
			},
			referenced: []string{"items/u/used.png"},
			wantResult: service.OrphanSweepResult{Found: 2, Bytes: 50},
		},
		{
			name: "young photos and thumbnails of used photos are kept",
			objects: map[string][]service.StoredObject{
				"items/": {
					{Key: "items/u/new.png", Size: 10, LastModified: young},
					{Key: "items/u/used.png.thumb480", Size: 5, LastModified: old},
					{Key: "items/u/used.png.w480.png", Size: 5, LastModified: old},
				},
			},
			referenced: []string{"items/u/used.png"},
			delete:     true,
		},
		{
			name: "delete mode removes orphans and thumbnails of unused photos",
			objects: map[string][]service.StoredObject{
				"items/":       {{Key: "items/u/lost.png.thumb480", Size: 5, LastModified: old}},
				"outfit-days/": {{Key: "outfit-days/2026-01-01/lost.png", Size: 15, LastModified: old}},
			},
			delete:      true,
			wantResult:  service.OrphanSweepResult{Found: 2, Bytes: 20, Deleted: 2},
			wantDeleted: []string{"items/u/lost.png.thumb480", "outfit-days/2026-01-01/lost.png"},
		},
		{
			name: "a photo that gains a row during the sweep is kept",
			objects: map[string][]service.StoredObject{
				"items/": {{Key: "items/u/a.png", Size: 1, LastModified: old}, {Key: "items/u/b.png", Size: 1, LastModified: old}},
			},
			recheck:     []string{"items/u/a.png"},
			delete:      true,
			wantResult:  service.OrphanSweepResult{Found: 2, Bytes: 2, Deleted: 1},
			wantDeleted: []string{"items/u/b.png"},
		},
		{
			name:        "deletes stop at the cap",
			objects:     map[string][]service.StoredObject{"items/": manyOrphans(service.OrphanPhotoDeleteCap+3, old)},
			delete:      true,
			wantResult:  service.OrphanSweepResult{Found: service.OrphanPhotoDeleteCap + 3, Bytes: service.OrphanPhotoDeleteCap + 3, Deleted: service.OrphanPhotoDeleteCap},
			wantDeleted: keysOf(manyOrphans(service.OrphanPhotoDeleteCap, old)),
		},
		{
			name:        "failed deletes are reported",
			objects:     map[string][]service.StoredObject{"items/": {{Key: "items/u/lost.png", Size: 1, LastModified: old}}},
			delete:      true,
			deleteErr:   s3Down,
			wantResult:  service.OrphanSweepResult{Found: 1, Bytes: 1},
			wantDeleted: []string{"items/u/lost.png"},
			wantErr:     s3Down,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockOrphanSweepStore(t)
			objects := mocks.NewMockOrphanSweepObjects(t)
			sweep, err := service.NewOrphanSweep(service.NewOrphanSweepInput{
				Store: store, Objects: objects, Logger: slog.New(slog.DiscardHandler), Meter: noop.NewMeterProvider().Meter("test"),
				Delete: tt.delete, Now: func() time.Time { return now },
			})
			require.NoError(t, err)

			store.EXPECT().ListReferencedImageKeys(mock.Anything).Return(tt.referenced, nil).Once()
			for _, prefix := range service.ImagePrefixes {
				objects.EXPECT().ListObjects(mock.Anything, prefix).Return(tt.objects[prefix], nil).Once()
			}
			if tt.wantResult.Found > 0 && tt.delete {
				store.EXPECT().ListReferencedImageKeys(mock.Anything).Return(append(tt.referenced, tt.recheck...), nil).Once()
			}
			for _, key := range tt.wantDeleted {
				objects.EXPECT().DeleteImage(mock.Anything, key).Return(tt.deleteErr).Once()
			}

			got, err := sweep.Run(t.Context())

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantResult, got)
		})
	}
}

func TestUnitOrphanSweepRunListErrors(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	tests := []struct {
		name      string
		storeErr  error
		objectErr error
	}{
		{name: "referenced keys fail to load", storeErr: boom},
		{name: "bucket listing fails", objectErr: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockOrphanSweepStore(t)
			objects := mocks.NewMockOrphanSweepObjects(t)
			sweep, err := service.NewOrphanSweep(service.NewOrphanSweepInput{
				Store: store, Objects: objects, Logger: slog.New(slog.DiscardHandler), Meter: noop.NewMeterProvider().Meter("test"), Delete: true,
			})
			require.NoError(t, err)
			store.EXPECT().ListReferencedImageKeys(mock.Anything).Return(nil, tt.storeErr).Once()
			if tt.storeErr == nil {
				objects.EXPECT().ListObjects(mock.Anything, service.ImagePrefixes[0]).Return(nil, tt.objectErr).Once()
			}

			_, err = sweep.Run(t.Context())

			require.ErrorIs(t, err, boom)
		})
	}
}

func manyOrphans(n int, modified time.Time) []service.StoredObject {
	objects := make([]service.StoredObject, n)
	for i := range objects {
		objects[i] = service.StoredObject{Key: fmt.Sprintf("items/u/%04d.png", i), Size: 1, LastModified: modified}
	}
	return objects
}

func keysOf(objects []service.StoredObject) []string {
	keys := make([]string, len(objects))
	for i, o := range objects {
		keys[i] = o.Key
	}
	return keys
}
