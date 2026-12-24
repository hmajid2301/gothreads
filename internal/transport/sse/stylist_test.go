package sse_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/sse"
	"gothreads/internal/transport/sse/mocks"
)

func TestUnitStylistStream(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	turnID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	events := make(chan ai.ChatEvent)
	stream := &ai.ChatStream{Events: events}

	svc := mocks.NewMockStylistService(t)
	svc.EXPECT().TakeTurn(mock.Anything, turnID).Return(userID, "dress me", nil)
	svc.EXPECT().Stream(mock.Anything, userID, "dress me").Return(stream, nil)

	items := mocks.NewMockStylistItems(t)
	items.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item{
		{ID: itemID, Name: "Blue shirt", Category: "Tops"},
	}, nil)

	handler := sse.NewStylistStreamHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, items)

	go func() {
		events <- ai.ChatEvent{Kind: ai.ChatEventProse, Text: "Try this: "}
		events <- ai.ChatEvent{Kind: ai.ChatEventOutfit, ItemIDs: []uuid.UUID{itemID}}
		events <- ai.ChatEvent{Kind: ai.ChatEventDone}
		close(events)
	}()

	req := httptest.NewRequest(http.MethodGet, "/ask/stream?turn="+turnID.String(), nil)
	rec := httptest.NewRecorder()
	handler.Stream(rec, req)

	body := rec.Body.String()
	assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
	assert.Contains(t, body, "Try this:")
	assert.Contains(t, body, "Blue shirt")
	assert.Contains(t, body, "event: done")
}

func TestUnitStylistStream_UnknownItemSkipsCard(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	turnID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	events := make(chan ai.ChatEvent)
	stream := &ai.ChatStream{Events: events}

	svc := mocks.NewMockStylistService(t)
	svc.EXPECT().TakeTurn(mock.Anything, turnID).Return(userID, "dress me", nil)
	svc.EXPECT().Stream(mock.Anything, userID, "dress me").Return(stream, nil)

	items := mocks.NewMockStylistItems(t)
	items.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return(nil, nil)

	handler := sse.NewStylistStreamHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, items)

	go func() {
		events <- ai.ChatEvent{Kind: ai.ChatEventProse, Text: "No card here."}
		events <- ai.ChatEvent{Kind: ai.ChatEventOutfit, ItemIDs: []uuid.UUID{itemID}}
		events <- ai.ChatEvent{Kind: ai.ChatEventDone}
		close(events)
	}()

	req := httptest.NewRequest(http.MethodGet, "/ask/stream?turn="+turnID.String(), nil)
	rec := httptest.NewRecorder()
	handler.Stream(rec, req)

	body := rec.Body.String()
	assert.Contains(t, body, "No card here.")
	assert.NotContains(t, body, "Suggested outfit")
}

func TestUnitStylistStream_TurnNotFound(t *testing.T) {
	t.Parallel()

	turnID := uuid.Must(uuid.NewV7())

	svc := mocks.NewMockStylistService(t)
	svc.EXPECT().TakeTurn(mock.Anything, turnID).Return(uuid.Nil, "", service.ErrTurnNotFound)

	items := mocks.NewMockStylistItems(t)
	handler := sse.NewStylistStreamHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, items)

	req := httptest.NewRequest(http.MethodGet, "/ask/stream?turn="+turnID.String(), nil)
	rec := httptest.NewRecorder()
	handler.Stream(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "event: done")
}
