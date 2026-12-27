package sse

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestDiffEvents(t *testing.T) {
	t.Parallel()

	eventID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	event := service.OutfitAIEvent{ID: eventID, Type: service.OutfitAIEventRateFailed, UpdatedAt: now}

	tests := []struct {
		name     string
		previous map[string]service.OutfitAIEvent
		current  []service.OutfitAIEvent
		wantLen  int
	}{
		{name: "new event emits", previous: map[string]service.OutfitAIEvent{}, current: []service.OutfitAIEvent{event}, wantLen: 1},
		{name: "unchanged event ignored", previous: map[string]service.OutfitAIEvent{eventID.String(): event}, current: []service.OutfitAIEvent{event}, wantLen: 0},
		{name: "updated event emits", previous: map[string]service.OutfitAIEvent{eventID.String(): event}, current: []service.OutfitAIEvent{{ID: eventID, Type: service.OutfitAIEventRateFailed, UpdatedAt: now.Add(time.Second)}}, wantLen: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			changed := diffEvents(tt.previous, tt.current)
			require.Len(t, changed, tt.wantLen)
		})
	}
}

func TestOutfitHandler_RenderOutfitAIEvent(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Oxford Shirt"}
	ratingValue := service.OutfitRatingResult{
		Score:        8,
		Feedback:     "Balanced outfit",
		Strengths:    []string{"Strong color harmony"},
		Improvements: []string{"Add a textured accessory"},
	}
	rating := service.OutfitAIEvent{Type: service.OutfitAIEventRateApplied, Rating: &ratingValue}

	t.Run("suggest applied renders selected items", func(t *testing.T) {
		t.Parallel()

		handler := NewOutfitHandler(logger, nil)
		jobID := uuid.Must(uuid.NewV7())
		html, err := handler.renderOutfitAIEvent(t.Context(), service.OutfitAIEvent{
			ID:   jobID,
			Type: service.OutfitAIEventSuggestApplied,
			Suggestion: &service.OutfitAISuggestionView{
				Name:        "Weekend Fit",
				Description: "Easy look",
				Items:       []service.OutfitAISuggestedItem{{Item: item, Reason: "Works well"}},
			},
		})
		require.NoError(t, err)
		require.Contains(t, html, "Weekend Fit")
		require.Contains(t, html, "Oxford Shirt")
		require.Contains(t, html, jobID.String())
	})

	t.Run("suggest failed uses message", func(t *testing.T) {
		t.Parallel()

		handler := NewOutfitHandler(logger, nil)
		html, err := handler.renderOutfitAIEvent(t.Context(), service.OutfitAIEvent{
			Type:    service.OutfitAIEventSuggestFailed,
			Message: "model unavailable",
		})
		require.NoError(t, err)
		require.Contains(t, html, "model unavailable")
	})

	t.Run("rate applied renders rating", func(t *testing.T) {
		t.Parallel()

		handler := NewOutfitHandler(logger, nil)
		html, err := handler.renderOutfitAIEvent(t.Context(), rating)
		require.NoError(t, err)
		require.Contains(t, html, "AI rating: ")
		require.Contains(t, html, `aria-controls="rating-review" aria-expanded="true"`)
		require.Contains(t, html, "Balanced outfit")
		require.Contains(t, html, "Strong color harmony")
	})

	t.Run("rate failed renders message", func(t *testing.T) {
		t.Parallel()

		handler := NewOutfitHandler(logger, nil)
		html, err := handler.renderOutfitAIEvent(t.Context(), service.OutfitAIEvent{
			Type:    service.OutfitAIEventRateFailed,
			Message: "AI rating unavailable. Please try again.",
		})
		require.NoError(t, err)
		require.Contains(t, html, "AI rating unavailable. Please try again.")
	})

	t.Run("unknown type returns empty payload", func(t *testing.T) {
		t.Parallel()

		handler := NewOutfitHandler(logger, nil)
		html, err := handler.renderOutfitAIEvent(t.Context(), service.OutfitAIEvent{})
		require.NoError(t, err)
		require.Empty(t, html)
	})
}

func TestOutfitHandler_StreamAIEvents_SkipsEventsBeforeConnect(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	old := service.OutfitAIEvent{
		ID:        uuid.Must(uuid.NewV7()),
		Type:      service.OutfitAIEventRateFailed,
		UpdatedAt: time.Now().Add(-time.Minute),
		Message:   "stale rating",
	}
	polls := 0
	handler := NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), outfitServiceStub{
		listRecentOutfitAIEventsFunc: func(_ context.Context, _ uuid.UUID, _ int32) ([]service.OutfitAIEvent, error) {
			polls++
			if polls == 1 {
				return []service.OutfitAIEvent{old}, nil
			}
			fresh := service.OutfitAIEvent{
				ID:        uuid.Must(uuid.NewV7()),
				Type:      service.OutfitAIEventRateFailed,
				UpdatedAt: time.Now(),
				Message:   "fresh rating",
			}
			return []service.OutfitAIEvent{fresh, old}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/outfits/ai/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header), flushFunc: cancel}

	handler.StreamAIEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Contains(t, w.body.String(), "fresh rating")
	require.NotContains(t, w.body.String(), "stale rating")
}

func TestOutfitHandler_StreamAIEvents_UnsupportedWriter(t *testing.T) {
	t.Parallel()

	handler := NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	req := httptest.NewRequest(http.MethodGet, "/outfits/ai/events", nil)
	w := &nonFlushingResponseWriter{header: make(http.Header)}

	handler.StreamAIEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Equal(t, 500, w.status)
	require.Contains(t, w.body.String(), "streaming unsupported")
}

func TestOutfitHandler_StreamAIEvents_WritesFailedRateEvent(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	event := service.OutfitAIEvent{
		ID:        uuid.Must(uuid.NewV7()),
		Type:      service.OutfitAIEventRateFailed,
		UpdatedAt: time.Now().Add(time.Second),
		Message:   "model unavailable",
	}
	handler := NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), outfitServiceStub{
		listRecentOutfitAIEventsFunc: func(_ context.Context, _ uuid.UUID, _ int32) ([]service.OutfitAIEvent, error) {
			return []service.OutfitAIEvent{event}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/outfits/ai/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header), flushFunc: cancel}

	handler.StreamAIEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Contains(t, w.body.String(), "model unavailable")
	require.Contains(t, w.body.String(), "data: ")
}

func TestOutfitHandler_StreamAIEvents_NoChangeWritesNothing(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	handler := NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), outfitServiceStub{
		listRecentOutfitAIEventsFunc: func(_ context.Context, _ uuid.UUID, _ int32) ([]service.OutfitAIEvent, error) {
			return nil, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/outfits/ai/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header)}

	handler.StreamAIEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Empty(t, w.body.String())
}

func TestOutfitHandler_StreamAIEvents_PollErrorStops(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	calls := 0
	handler := NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), outfitServiceStub{
		listRecentOutfitAIEventsFunc: func(_ context.Context, _ uuid.UUID, _ int32) ([]service.OutfitAIEvent, error) {
			calls++
			if calls <= 1 {
				return nil, nil
			}
			return nil, assertiveSSEErr("poll failed")
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/outfits/ai/events", nil).WithContext(ctx)
	w := &flushRecorder{header: make(http.Header)}

	handler.StreamAIEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Empty(t, w.body.String())
}

func TestOutfitHandler_StreamAIEvents_WriteErrorStops(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	event := service.OutfitAIEvent{
		ID:        uuid.Must(uuid.NewV7()),
		Type:      service.OutfitAIEventRateFailed,
		UpdatedAt: time.Now().Add(time.Second),
		Message:   "model unavailable",
	}
	handler := NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), outfitServiceStub{
		listRecentOutfitAIEventsFunc: func(_ context.Context, _ uuid.UUID, _ int32) ([]service.OutfitAIEvent, error) {
			return []service.OutfitAIEvent{event}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/outfits/ai/events", nil).WithContext(ctx)
	w := &failingFlushRecorder{flushRecorder: flushRecorder{header: make(http.Header)}, err: assertiveSSEErr("write failed")}

	handler.StreamAIEvents(w, req, uuid.Must(uuid.NewV7()))

	require.Empty(t, w.body.String())
}

type outfitServiceStub struct {
	listRecentOutfitAIEventsFunc func(context.Context, uuid.UUID, int32) ([]service.OutfitAIEvent, error)
}

func (s outfitServiceStub) ListRecentOutfitAIEvents(ctx context.Context, userID uuid.UUID, limit int32) ([]service.OutfitAIEvent, error) {
	if s.listRecentOutfitAIEventsFunc == nil {
		return nil, nil
	}
	return s.listRecentOutfitAIEventsFunc(ctx, userID, limit)
}
