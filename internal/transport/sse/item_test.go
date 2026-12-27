package sse

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestItemHandler_StreamUploadEvents_UnsupportedWriter(t *testing.T) {
	t.Parallel()

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	req := httptest.NewRequest("GET", "/items/uploads/events", nil)
	w := &nonFlushingResponseWriter{header: make(map[string][]string)}
	userID := uuid.Must(uuid.NewV7())

	handler.StreamUploadEvents(w, req, userID)

	require.Equal(t, 500, w.status)
	require.Contains(t, w.body.String(), "streaming unsupported")
}

func TestUnitItemHandler_RenderUploadEventHTML(t *testing.T) {
	t.Parallel()

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()

	t.Run("completed upload requests a closet refresh instead of prepending a card", func(t *testing.T) {
		t.Parallel()

		previous := map[string]service.ItemUpload{
			uploadID.String(): {
				ID:        uploadID,
				Status:    service.ItemUploadStatusQueued,
				UpdatedAt: now,
			},
		}
		current := []service.ItemUpload{{
			ID:             uploadID,
			SourceFilename: "shirt.png",
			Status:         service.ItemUploadStatusCompleted,
			UpdatedAt:      now.Add(time.Second),
			CreatedItem: &service.ItemUploadCreatedItem{
				Name:     "New Boots",
				Category: "Shoes",
			},
		}}

		html, err := handler.renderUploadEventHTML(t.Context(), previous, current)
		require.NoError(t, err)
		require.Contains(t, html, `id="item-upload-queue-panel"`)
		require.Contains(t, html, "New Boots added to wardrobe")
		require.NotContains(t, html, `hx-swap-oob="afterbegin:#wardrobe-grid"`)
		require.Contains(t, html, `x-init="$dispatch('item-upload-completed')"`)
	})

	t.Run("renders failed upload toast", func(t *testing.T) {
		t.Parallel()

		previous := map[string]service.ItemUpload{
			uploadID.String(): {
				ID:        uploadID,
				Status:    service.ItemUploadStatusProcessing,
				UpdatedAt: now,
			},
		}
		current := []service.ItemUpload{{
			ID:             uploadID,
			SourceFilename: "shirt.png",
			Status:         service.ItemUploadStatusFailed,
			UpdatedAt:      now.Add(time.Second),
		}}

		html, err := handler.renderUploadEventHTML(t.Context(), previous, current)
		require.NoError(t, err)
		require.Contains(t, html, "shirt.png failed")
		require.NotContains(t, html, "item-upload-completed")
	})

	t.Run("toasts follow the persisted outcome", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			status  service.ItemUploadStatus
			want    string
			missing []string
		}{
			{name: "retrying is not announced as a failure", status: service.ItemUploadStatusRetrying, missing: []string{" failed", "needs your help"}},
			{name: "needs help asks the user to act", status: service.ItemUploadStatusNeedsHelp, want: "shop.example/p/1 needs your help", missing: []string{" failed"}},
		}
		for _, tt := range tests {
			previous := map[string]service.ItemUpload{uploadID.String(): {ID: uploadID, Status: service.ItemUploadStatusProcessing, UpdatedAt: now}}
			current := []service.ItemUpload{{ID: uploadID, Kind: service.ItemImportLinkJobKind, SourceURL: "shop.example/p/1", Status: tt.status, UpdatedAt: now.Add(time.Second)}}

			html, err := handler.renderUploadEventHTML(t.Context(), previous, current)

			require.NoError(t, err, tt.name)
			if tt.want != "" {
				require.Contains(t, html, tt.want, tt.name)
			}
			for _, m := range tt.missing {
				require.NotContains(t, html, m, tt.name)
			}
		}
	})

	t.Run("no status change only renders queue panel", func(t *testing.T) {
		t.Parallel()

		previous := map[string]service.ItemUpload{
			uploadID.String(): {
				ID:        uploadID,
				Status:    service.ItemUploadStatusQueued,
				UpdatedAt: now,
			},
		}
		current := []service.ItemUpload{{
			ID:             uploadID,
			SourceFilename: "shirt.png",
			Status:         service.ItemUploadStatusQueued,
			UpdatedAt:      now,
		}}

		html, err := handler.renderUploadEventHTML(t.Context(), previous, current)
		require.NoError(t, err)
		require.Contains(t, html, `id="item-upload-queue-panel"`)
		require.NotContains(t, html, "added to wardrobe")
		require.NotContains(t, html, " failed")
		require.NotContains(t, html, "item-upload-completed")
	})
}

func TestUploadsChanged(t *testing.T) {
	t.Parallel()

	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	base := service.ItemUpload{ID: uploadID, Status: service.ItemUploadStatusQueued, UpdatedAt: now}

	tests := []struct {
		name     string
		previous map[string]service.ItemUpload
		current  []service.ItemUpload
		want     bool
	}{
		{
			name:     "same uploads unchanged",
			previous: map[string]service.ItemUpload{uploadID.String(): base},
			current:  []service.ItemUpload{base},
			want:     false,
		},
		{
			name:     "different length",
			previous: map[string]service.ItemUpload{},
			current:  []service.ItemUpload{base},
			want:     true,
		},
		{
			name:     "status changed",
			previous: map[string]service.ItemUpload{uploadID.String(): base},
			current:  []service.ItemUpload{{ID: uploadID, Status: service.ItemUploadStatusCompleted, UpdatedAt: now}},
			want:     true,
		},
		{
			name:     "error changed",
			previous: map[string]service.ItemUpload{uploadID.String(): base},
			current:  []service.ItemUpload{{ID: uploadID, Status: base.Status, UpdatedAt: now, ErrorMessage: "boom"}},
			want:     true,
		},
		{
			name:     "missing previous upload",
			previous: map[string]service.ItemUpload{uuid.Must(uuid.NewV7()).String(): base},
			current:  []service.ItemUpload{base},
			want:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, uploadsChanged(tt.previous, tt.current))
		})
	}
}

func TestItemHandler_RenderUploadEventHTML_UsesSourceFilenameWhenCreatedItemMissingName(t *testing.T) {
	t.Parallel()

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()

	html, err := handler.renderUploadEventHTML(t.Context(), map[string]service.ItemUpload{
		uploadID.String(): {ID: uploadID, Status: service.ItemUploadStatusQueued, UpdatedAt: now},
	}, []service.ItemUpload{{
		ID:             uploadID,
		SourceFilename: "shirt.png",
		Status:         service.ItemUploadStatusCompleted,
		UpdatedAt:      now.Add(time.Second),
		CreatedItem:    &service.ItemUploadCreatedItem{},
	}})
	require.NoError(t, err)
	require.True(t, strings.Contains(html, "shirt.png added to wardrobe"))
}

func TestUnitItemHandler_RenderUploadEventHTML_ItemPhoto(t *testing.T) {
	t.Parallel()

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()

	html, err := handler.renderUploadEventHTML(t.Context(), map[string]service.ItemUpload{
		uploadID.String(): {ID: uploadID, Status: service.ItemUploadStatusProcessing, UpdatedAt: now},
	}, []service.ItemUpload{{
		ID: uploadID, Kind: service.ItemPhotoJobKind, SourceFilename: "back.png", Status: service.ItemUploadStatusCompleted, UpdatedAt: now.Add(time.Second),
		Photo: &service.ItemUploadPhoto{ItemID: uuid.Must(uuid.NewV7()), ItemName: "Navy Oxford Shirt"},
	}})
	require.NoError(t, err)
	require.Contains(t, html, "Photo added to Navy Oxford Shirt")
	require.NotContains(t, html, "added to wardrobe")
}

func TestItemHandler_StreamUploadEvents_ListInitialError(t *testing.T) {
	t.Parallel()

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), itemServiceStub{
		listRecentItemUploadsFunc: func(context.Context, uuid.UUID, int32) ([]service.ItemUpload, error) {
			return nil, assertiveSSEErr("boom")
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/items/uploads/events", nil)
	w := &flushRecorder{header: make(http.Header)}

	handler.StreamUploadEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Equal(t, "text/event-stream", w.header.Get("Content-Type"))
	require.Empty(t, w.body.String())
}

func TestItemHandler_StreamUploadEvents_WritesChangedEvent(t *testing.T) {
	t.Parallel()

	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), itemServiceStub{
		listRecentItemUploadsFunc: func(context.Context, uuid.UUID, int32) ([]service.ItemUpload, error) {
			calls++
			if calls == 1 {
				return []service.ItemUpload{{ID: uploadID, SourceFilename: "shirt.png", Status: service.ItemUploadStatusQueued, UpdatedAt: now}}, nil
			}
			return []service.ItemUpload{{
				ID:             uploadID,
				SourceFilename: "shirt.png",
				Status:         service.ItemUploadStatusCompleted,
				UpdatedAt:      now.Add(time.Second),
				CreatedItem:    &service.ItemUploadCreatedItem{Name: "Oxford Shirt"},
			}}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/items/uploads/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header), flushFunc: cancel}

	handler.StreamUploadEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Contains(t, w.body.String(), "Oxford Shirt added to wardrobe")
	require.Contains(t, w.body.String(), "data: ")
}

func TestItemHandler_StreamUploadEvents_NoChangeWritesNothing(t *testing.T) {
	t.Parallel()

	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	ctx, cancel := context.WithTimeout(t.Context(), 1100*time.Millisecond)
	defer cancel()

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), itemServiceStub{
		listRecentItemUploadsFunc: func(context.Context, uuid.UUID, int32) ([]service.ItemUpload, error) {
			return []service.ItemUpload{{ID: uploadID, SourceFilename: "shirt.png", Status: service.ItemUploadStatusQueued, UpdatedAt: now}}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/items/uploads/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header)}

	handler.StreamUploadEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Empty(t, w.body.String())
}

func TestItemHandler_StreamUploadEvents_PollErrorStops(t *testing.T) {
	t.Parallel()

	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	ctx, cancel := context.WithTimeout(t.Context(), 1100*time.Millisecond)
	defer cancel()
	calls := 0

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), itemServiceStub{
		listRecentItemUploadsFunc: func(context.Context, uuid.UUID, int32) ([]service.ItemUpload, error) {
			calls++
			if calls == 1 {
				return []service.ItemUpload{{ID: uploadID, SourceFilename: "shirt.png", Status: service.ItemUploadStatusQueued, UpdatedAt: now}}, nil
			}
			return nil, assertiveSSEErr("poll failed")
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/items/uploads/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header)}

	handler.StreamUploadEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Empty(t, w.body.String())
}

func TestItemHandler_StreamUploadEvents_WriteErrorStops(t *testing.T) {
	t.Parallel()

	uploadID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	ctx, cancel := context.WithTimeout(t.Context(), 1100*time.Millisecond)
	defer cancel()
	calls := 0

	handler := NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), itemServiceStub{
		listRecentItemUploadsFunc: func(context.Context, uuid.UUID, int32) ([]service.ItemUpload, error) {
			calls++
			if calls == 1 {
				return []service.ItemUpload{{ID: uploadID, SourceFilename: "shirt.png", Status: service.ItemUploadStatusQueued, UpdatedAt: now}}, nil
			}
			return []service.ItemUpload{{
				ID:             uploadID,
				SourceFilename: "shirt.png",
				Status:         service.ItemUploadStatusCompleted,
				UpdatedAt:      now.Add(time.Second),
				CreatedItem:    &service.ItemUploadCreatedItem{Name: "Oxford Shirt"},
			}}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/items/uploads/events", nil).WithContext(ctx)
	w := &failingFlushRecorder{flushRecorder: flushRecorder{header: make(http.Header)}, err: assertiveSSEErr("write failed")}

	handler.StreamUploadEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Empty(t, w.body.String())
}

type nonFlushingResponseWriter struct {
	header http.Header
	body   strings.Builder
	status int
}

func (w *nonFlushingResponseWriter) Header() http.Header {
	return w.header
}

func (w *nonFlushingResponseWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.body.Write(b)
}

func (w *nonFlushingResponseWriter) WriteHeader(statusCode int) {
	w.status = statusCode
}

type flushRecorder struct {
	header    http.Header
	body      strings.Builder
	status    int
	flushFunc func()
}

func (w *flushRecorder) Header() http.Header {
	return w.header
}

func (w *flushRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.body.Write(b)
}

func (w *flushRecorder) WriteHeader(statusCode int) {
	w.status = statusCode
}

func (w *flushRecorder) Flush() {
	if w.flushFunc != nil {
		w.flushFunc()
	}
}

type failingFlushRecorder struct {
	flushRecorder
	err error
}

func (w *failingFlushRecorder) Write(_ []byte) (int, error) {
	return 0, w.err
}

type itemServiceStub struct {
	listRecentItemUploadsFunc func(context.Context, uuid.UUID, int32) ([]service.ItemUpload, error)
}

func (s itemServiceStub) ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]service.ItemUpload, error) {
	return s.listRecentItemUploadsFunc(ctx, userID, limit)
}

type assertiveSSEErr string

func (e assertiveSSEErr) Error() string {
	return string(e)
}
