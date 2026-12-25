package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitInsightsHandler_Inbox(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode int
		want     []string
	}{
		{name: "renders the inbox", wantCode: http.StatusOK, want: []string{"<!doctype html>", `id="insight-list"`, "Tee has been in the wash for 6 days"}},
		{name: "load error", err: assert.AnError, wantCode: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInsightsHandlerMocks(t)
			m.inbox.EXPECT().Inbox(mock.Anything).Return(inboxWith(washCard), tt.err)

			w := httptest.NewRecorder()
			m.handler().Inbox(w, authedRequest(t, http.MethodGet, "/insights", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitInsightsHandler_Card(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		key      string
		err      error
		wantCode int
		want     []string
	}{
		{
			name: "renders the detail", key: washCard.Key, wantCode: http.StatusOK,
			want: []string{"marked washed", `hx-post="/insights/cards/stuck_wash:2026-12-19/clear"`, `hx-post="/insights/cards/stuck_wash:2026-12-19/snooze"`, "Not useful"},
		},
		{name: "unknown rule", key: "weather:today", err: service.ErrInvalidInsightKey, wantCode: http.StatusBadRequest},
		{name: "gone", key: "stuck_wash:2026-12-01", err: service.ErrInsightNotFound, wantCode: http.StatusNotFound, want: []string{"sorted itself out"}},
		{name: "load error", key: washCard.Key, err: assert.AnError, wantCode: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInsightsHandlerMocks(t)
			m.inbox.EXPECT().Card(mock.Anything, tt.key).Return(washCard, tt.err)
			req := authedRequest(t, http.MethodGet, "/insights/cards/x", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("key", tt.key)

			w := httptest.NewRecorder()
			m.handler().Card(w, req)

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitInsightsHandler_SetState(t *testing.T) {
	t.Parallel()

	key := washCard.Key
	snoozeUntil := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	next := fmt.Sprintf("/outfits/new?items=%s", uuid.Must(uuid.NewV7()))

	tests := []struct {
		name         string
		action       string
		query        string
		set          *service.SetInsightStateInput
		saved        service.InsightState
		setErr       error
		after        service.InboxView
		wantCode     int
		wantRedirect string
		want         []string
		notWant      []string
	}{
		{
			name: "done", action: "clear", set: &service.SetInsightStateInput{Key: key, State: service.InsightCleared}, after: inboxWith(washCard),
			wantCode: http.StatusOK,
			want: []string{
				`id="insights-lead" hx-swap-oob="true"`, `id="insights-cleared" hx-swap-oob="true"`, "Marked done",
				`hx-delete="/insights/cards/stuck_wash:2026-12-19/state"`, ">Undo<",
			},
			notWant: []string{`id="insight-cards"`},
		},
		{
			name: "snooze", action: "snooze", set: &service.SetInsightStateInput{Key: key, State: service.InsightSnoozed},
			saved: service.InsightState{SnoozeUntil: &snoozeUntil}, after: inboxWith(washCard), wantCode: http.StatusOK, want: []string{"Snoozed until Fri 1 Jan", ">Undo<"},
		},
		{
			name: "not useful", action: "dismiss", set: &service.SetInsightStateInput{Key: key, State: service.InsightDismissed}, after: inboxWith(washCard),
			wantCode: http.StatusOK, want: []string{"Won&#39;t show this one again", ">Undo<"},
		},
		{
			name: "the last card shows the empty state", action: "clear", set: &service.SetInsightStateInput{Key: key, State: service.InsightCleared},
			wantCode: http.StatusOK, want: []string{`id="insight-cards" hx-swap-oob="true"`, "Nothing needs a look this week."},
		},
		{name: "unknown action", action: "explode", wantCode: http.StatusNotFound},
		{
			name: "unknown rule", action: "clear", set: &service.SetInsightStateInput{Key: key, State: service.InsightCleared},
			setErr: service.ErrInvalidInsightKey, wantCode: http.StatusBadRequest,
		},
		{
			name: "store error", action: "clear", set: &service.SetInsightStateInput{Key: key, State: service.InsightCleared},
			setErr: assert.AnError, wantCode: http.StatusInternalServerError,
		},
		{
			name: "a followed link clears and redirects", action: "clear", query: fmt.Sprintf("?next=%s&action=styled", url.QueryEscape(next)),
			set: &service.SetInsightStateInput{Key: key, State: service.InsightCleared, Action: "styled"}, wantCode: http.StatusOK, wantRedirect: next,
		},
		{name: "an absolute next is rejected", action: "clear", query: fmt.Sprintf("?next=%s", url.QueryEscape("//evil.example/x")), wantCode: http.StatusBadRequest},
		{name: "next only clears", action: "snooze", query: "?next=%2Fcalendar", wantCode: http.StatusBadRequest},
		{name: "unknown link action", action: "clear", query: "?next=%2Fcalendar&action=burned", wantCode: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInsightsHandlerMocks(t)
			if tt.set != nil {
				m.states.EXPECT().Set(mock.Anything, *tt.set).Return(tt.saved, tt.setErr)
			}
			if tt.wantCode == http.StatusOK && tt.wantRedirect == "" {
				m.inbox.EXPECT().Inbox(mock.Anything).Return(tt.after, nil)
			}
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/insights/cards/x/%s%s", tt.action, tt.query), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("key", key)
			req.SetPathValue("action", tt.action)

			w := httptest.NewRecorder()
			m.handler().SetState(w, req)

			assert.Equal(t, tt.wantCode, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitInsightsHandler_ClearState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		err         error
		wantCode    int
		wantRefresh string
	}{
		{name: "undo refreshes the inbox", wantCode: http.StatusOK, wantRefresh: "true"},
		{name: "unknown rule", err: service.ErrInvalidInsightKey, wantCode: http.StatusBadRequest},
		{name: "store error", err: assert.AnError, wantCode: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInsightsHandlerMocks(t)
			m.states.EXPECT().Undo(mock.Anything, washCard.Key).Return(tt.err)
			req := authedRequest(t, http.MethodDelete, "/insights/cards/x/state", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("key", washCard.Key)

			w := httptest.NewRecorder()
			m.handler().ClearState(w, req)

			assert.Equal(t, tt.wantCode, w.Code)
			assert.Equal(t, tt.wantRefresh, w.Header().Get("HX-Refresh"))
		})
	}
}

var washCard = service.Insight{
	Key: "stuck_wash:2026-12-19", Rule: service.RuleStuckWash, Headline: "Tee has been in the wash for 6 days", Evidence: "Since Sat 19 Dec", Badge: "1",
	Why:    "These went into the wash 5 or more days ago and haven't been marked washed.",
	Items:  []service.ItemRef{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Note: "6 days"}},
	Action: service.InsightAction{Label: "Mark washed", Post: "/items/bulk", Record: "marked_washed", ClearsOnSuccess: true},
}

func inboxWith(cards ...service.Insight) service.InboxView {
	return service.InboxView{Cards: cards, HasWears: true}
}

type insightsHandlerMocks struct {
	inbox  *mocks.MockInsightsInbox
	states *mocks.MockInsightStates
}

func newInsightsHandlerMocks(t *testing.T) insightsHandlerMocks {
	return insightsHandlerMocks{inbox: mocks.NewMockInsightsInbox(t), states: mocks.NewMockInsightStates(t)}
}

func (m insightsHandlerMocks) handler() *handlers.InsightsHandler {
	return handlers.NewInsightsHandler(handlers.NewInsightsHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Inbox: m.inbox, States: m.states,
	})
}
