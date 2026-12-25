package sse_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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
	conversationID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	missingID := uuid.Must(uuid.NewV7())
	shirt := service.Item{ID: itemID, Name: "Blue shirt", Category: "Tops"}

	tests := []struct {
		name       string
		events     []ai.ChatEvent
		disconnect bool
		wantParts  []service.StylistPart
		contains   []string
		notContain []string
	}{
		{
			name: "renders prose and outfit cards and saves the reply",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "Try this: "},
				{Kind: ai.ChatEventOutfit, ItemIDs: []uuid.UUID{itemID}},
				{Kind: ai.ChatEventProse, Text: " for work."},
				{Kind: ai.ChatEventDone},
			},
			wantParts: []service.StylistPart{
				{Kind: service.StylistPartProse, Text: "Try this: "},
				{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{itemID}},
				{Kind: service.StylistPartProse, Text: " for work."},
			},
			contains: []string{"Try this:", "Blue shirt", "event: done"},
		},
		{
			name: "outfits with unknown items are neither shown nor saved",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "No card here."},
				{Kind: ai.ChatEventOutfit, ItemIDs: []uuid.UUID{missingID}},
				{Kind: ai.ChatEventDone},
			},
			wantParts:  []service.StylistPart{{Kind: service.StylistPartProse, Text: "No card here."}},
			contains:   []string{"No card here."},
			notContain: []string{"Suggested outfit"},
		},
		{
			name: "a stream error saves the partial reply",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "Half an ans"},
				{Kind: ai.ChatEventError, Err: assert.AnError},
			},
			wantParts: []service.StylistPart{{Kind: service.StylistPartProse, Text: "Half an ans"}},
			contains:  []string{"Half an ans", "couldn't answer", "event: done"},
		},
		{
			name: "a client disconnect saves the partial reply",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "Before you left"},
			},
			disconnect: true,
			wantParts:  []service.StylistPart{{Kind: service.StylistPartProse, Text: "Before you left"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			turn := service.StylistTurn{ID: uuid.Must(uuid.NewV7()), UserID: userID, ConversationID: conversationID, Message: "dress me"}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			events := make(chan ai.ChatEvent)
			svc := mocks.NewMockStylistService(t)
			svc.EXPECT().TakeTurn(mock.Anything, turn.ID).Return(turn, nil)
			svc.EXPECT().Stream(mock.Anything, turn).Return(&ai.ChatStream{Events: events}, nil)
			svc.EXPECT().SaveReply(mock.Anything, service.SaveReplyInput{UserID: userID, ConversationID: conversationID, Parts: tt.wantParts}).
				RunAndReturn(func(ctx context.Context, _ service.SaveReplyInput) error {
					assert.NoError(t, ctx.Err(), "the reply is saved on a live context")
					return nil
				}).Once()

			items := mocks.NewMockStylistItems(t)
			items.EXPECT().ListItemsByID(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, ids []uuid.UUID) ([]service.Item, error) {
				if ids[0] == itemID {
					return []service.Item{shirt}, nil
				}
				return nil, nil
			}).Maybe()

			handler := sse.NewStylistStreamHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, items)

			go func() {
				defer close(events)
				for _, ev := range tt.events {
					events <- ev
				}
				if tt.disconnect {
					cancel()
				}
			}()

			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/ask/stream?turn="+turn.ID.String(), nil)
			rec := httptest.NewRecorder()
			handler.Stream(rec, req)

			body := rec.Body.String()
			assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
			for _, want := range tt.contains {
				assert.Contains(t, body, want)
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, body, unwanted)
			}
		})
	}
}

func TestUnitStylistStream_TurnNotFound(t *testing.T) {
	t.Parallel()

	turnID := uuid.Must(uuid.NewV7())

	svc := mocks.NewMockStylistService(t)
	svc.EXPECT().TakeTurn(mock.Anything, turnID).Return(service.StylistTurn{}, service.ErrTurnNotFound)

	items := mocks.NewMockStylistItems(t)
	handler := sse.NewStylistStreamHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, items)

	req := httptest.NewRequest(http.MethodGet, "/ask/stream?turn="+turnID.String(), nil)
	rec := httptest.NewRecorder()
	handler.Stream(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "event: done")
}

func TestUnitStylistStream_ProseRuns(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	missingID := uuid.Must(uuid.NewV7())
	shirt := service.Item{ID: itemID, Name: "Blue shirt", Category: "Tops"}

	type wantMessage struct {
		id       string
		oob      bool
		contains string
	}
	tests := []struct {
		name   string
		events []ai.ChatEvent
		want   []wantMessage
	}{
		{
			name: "later chunks re-render the whole run over the first element",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "Wear **bo"},
				{Kind: ai.ChatEventProse, Text: "ld** colours:\n- tee"},
				{Kind: ai.ChatEventProse, Text: "\n- jeans"},
				{Kind: ai.ChatEventDone},
			},
			want: []wantMessage{
				{id: "1", contains: "<p>Wear **bo</p>"},
				{id: "1", oob: true, contains: "<p>Wear <strong>bold</strong> colours:</p>\n<ul>\n<li>tee</li>\n</ul>"},
				{id: "1", oob: true, contains: "<li>tee</li>\n<li>jeans</li>"},
			},
		},
		{
			name: "an outfit ends the run so the next prose starts a new element",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "Try "},
				{Kind: ai.ChatEventProse, Text: "this:"},
				{Kind: ai.ChatEventOutfit, ItemIDs: []uuid.UUID{itemID}},
				{Kind: ai.ChatEventProse, Text: "For *work*."},
				{Kind: ai.ChatEventDone},
			},
			want: []wantMessage{
				{id: "1", contains: "<p>Try</p>"},
				{id: "1", oob: true, contains: "<p>Try this:</p>"},
				{contains: "Blue shirt"},
				{id: "2", contains: "<p>For <em>work</em>.</p>"},
			},
		},
		{
			name: "an outfit with unknown items keeps the run going",
			events: []ai.ChatEvent{
				{Kind: ai.ChatEventProse, Text: "One "},
				{Kind: ai.ChatEventOutfit, ItemIDs: []uuid.UUID{missingID}},
				{Kind: ai.ChatEventProse, Text: "run"},
				{Kind: ai.ChatEventDone},
			},
			want: []wantMessage{
				{id: "1", contains: "<p>One</p>"},
				{id: "1", oob: true, contains: "<p>One run</p>"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			turn := service.StylistTurn{ID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7()), ConversationID: uuid.Must(uuid.NewV7())}
			events := make(chan ai.ChatEvent, len(tt.events))
			for _, ev := range tt.events {
				events <- ev
			}
			close(events)

			svc := mocks.NewMockStylistService(t)
			svc.EXPECT().TakeTurn(mock.Anything, turn.ID).Return(turn, nil)
			svc.EXPECT().Stream(mock.Anything, turn).Return(&ai.ChatStream{Events: events}, nil)
			svc.EXPECT().SaveReply(mock.Anything, mock.Anything).Return(nil).Once()

			items := mocks.NewMockStylistItems(t)
			items.EXPECT().ListItemsByID(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, ids []uuid.UUID) ([]service.Item, error) {
				if ids[0] == itemID {
					return []service.Item{shirt}, nil
				}
				return nil, nil
			}).Maybe()

			handler := sse.NewStylistStreamHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, items)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ask/stream?turn="+turn.ID.String(), nil)
			rec := httptest.NewRecorder()
			handler.Stream(rec, req)

			messages := sseMessages(rec.Body.String())
			require.Len(t, messages, len(tt.want))
			for i, want := range tt.want {
				assert.Contains(t, messages[i], want.contains)
				if want.id != "" {
					assert.Contains(t, messages[i], fmt.Sprintf(`id="ask-prose-%s-%s"`, turn.ID, want.id))
				}
				assert.Equal(t, want.oob, strings.Contains(messages[i], `hx-swap-oob="outerHTML"`), "message %d oob", i)
			}
		})
	}
}

func sseMessages(body string) []string {
	var messages []string
	for event := range strings.SplitSeq(body, "\n\n") {
		if event == "" || strings.HasPrefix(event, "event: done") {
			continue
		}
		var lines []string
		for line := range strings.SplitSeq(event, "\n") {
			lines = append(lines, strings.TrimPrefix(line, "data: "))
		}
		messages = append(messages, strings.Join(lines, "\n"))
	}
	return messages
}
