package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitStylistHandlerAsk(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	turnID := uuid.Must(uuid.NewV7())

	newHandler := func(svc handlers.StylistService) *handlers.StylistHandler {
		return handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
			Service:  svc,
			Validate: validator.New(),
		})
	}

	do := func(h *handlers.StylistHandler, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/ask", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
		rec := httptest.NewRecorder()
		h.Ask(rec, req)
		return rec
	}

	t.Run("empty message", func(t *testing.T) {
		svc := mocks.NewMockStylistService(t)
		h := newHandler(svc)

		rec := do(h, "message=")

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), `role="alert"`)
	})

	t.Run("message too long", func(t *testing.T) {
		svc := mocks.NewMockStylistService(t)
		h := newHandler(svc)

		rec := do(h, "message="+strings.Repeat("a", 2001))

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), "Use at most 2000 characters.")
	})

	t.Run("valid message", func(t *testing.T) {
		svc := mocks.NewMockStylistService(t)
		svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, Latest: true, Message: "dress me"}).Return(service.StylistTurn{ID: turnID}, nil)
		h := newHandler(svc)

		rec := do(h, "message=dress+me")

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `sse-connect="/ask/stream?turn=`+turnID.String()+`"`)
	})

	t.Run("begin turn error", func(t *testing.T) {
		svc := mocks.NewMockStylistService(t)
		svc.EXPECT().BeginTurn(mock.Anything, mock.Anything).Return(service.StylistTurn{}, assert.AnError)
		h := newHandler(svc)

		rec := do(h, "message=dress+me")

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})
}

func TestUnitStylistHandlerAskViews(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	turnID := uuid.Must(uuid.NewV7())
	conversationID := uuid.Must(uuid.NewV7())
	connect := `sse-connect="/ask/stream?turn=` + turnID.String() + `"`
	conversations := []service.StylistConversation{{ID: conversationID, Title: "Dress me"}}

	tests := []struct {
		name       string
		body       string
		setup      func(svc *mocks.MockStylistService)
		wantCode   int
		wantPush   string
		contains   []string
		notContain []string
	}{
		{
			name: "card view appends to the latest conversation and returns only the stream",
			body: "message=dress+me",
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, Latest: true, Message: "dress me"}).
					Return(service.StylistTurn{ID: turnID, UserID: userID, ConversationID: conversationID}, nil)
			},
			wantCode:   http.StatusOK,
			contains:   []string{connect},
			notContain: []string{"dress me", "bg-secondary", "hx-swap-oob"},
		},
		{
			name: "first chat message starts a conversation and pushes its URL",
			body: "message=dress+me&view=chat&conversation_id=",
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, Message: "dress me"}).
					Return(service.StylistTurn{ID: turnID, UserID: userID, ConversationID: conversationID, NewConversation: true}, nil)
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(conversations, nil)
			},
			wantCode: http.StatusOK,
			wantPush: "/ask/" + conversationID.String(),
			contains: []string{
				connect, "dress me", "bg-secondary",
				`id="ask-errors" hx-swap-oob="innerHTML"`,
				`value="` + conversationID.String() + `" hx-swap-oob="true"`,
				`id="ask-conversations" hx-swap-oob="innerHTML"`,
				`aria-current="page"`,
				`id="ask-heading" hx-swap-oob="true"`,
			},
		},
		{
			name: "start screen message swaps in the whole chat and pushes its URL",
			body: "message=dress+me&view=start",
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, Message: "dress me"}).
					Return(service.StylistTurn{ID: turnID, UserID: userID, ConversationID: conversationID, NewConversation: true}, nil)
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(conversations, nil)
			},
			wantCode: http.StatusOK,
			wantPush: "/ask/" + conversationID.String(),
			contains: []string{
				`id="ask-root"`, connect, "dress me", ">Dress me</h2>",
				`id="ask-sidebar"`, `aria-current="page"`,
				`id="ask-conversation-id" name="conversation_id" value="` + conversationID.String() + `"`,
			},
			notContain: []string{"hx-swap-oob", "<!doctype", "What are we dressing for?"},
		},
		{
			name: "start screen still swaps in the chat when the chat list fails",
			body: "message=dress+me&view=start",
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, Message: "dress me"}).
					Return(service.StylistTurn{ID: turnID, UserID: userID, ConversationID: conversationID, NewConversation: true}, nil)
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(nil, assert.AnError)
			},
			wantCode:   http.StatusOK,
			wantPush:   "/ask/" + conversationID.String(),
			contains:   []string{`id="ask-root"`, connect, `value="` + conversationID.String() + `"`},
			notContain: []string{`id="ask-sidebar"`},
		},
		{
			name: "follow-up goes to the posted conversation without pushing a URL",
			body: "message=dress+me&view=chat&conversation_id=" + conversationID.String(),
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, ConversationID: conversationID, Message: "dress me"}).
					Return(service.StylistTurn{ID: turnID, UserID: userID, ConversationID: conversationID}, nil)
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(conversations, nil)
			},
			wantCode:   http.StatusOK,
			contains:   []string{connect, `id="ask-conversations" hx-swap-oob="innerHTML"`},
			notContain: []string{`id="ask-heading"`},
		},
		{
			name: "someone else's conversation is not found",
			body: "message=dress+me&view=chat&conversation_id=" + conversationID.String(),
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().BeginTurn(mock.Anything, mock.Anything).Return(service.StylistTurn{}, service.ErrConversationNotFound)
			},
			wantCode: http.StatusNotFound,
			contains: []string{"Chat not found"},
		},
		{
			name:     "malformed conversation id is rejected",
			body:     "message=dress+me&view=chat&conversation_id=nope",
			setup:    func(*mocks.MockStylistService) {},
			wantCode: http.StatusBadRequest,
			contains: []string{`role="alert"`},
		},
		{
			name:     "unknown view is rejected",
			body:     "message=dress+me&view=widget",
			setup:    func(*mocks.MockStylistService) {},
			wantCode: http.StatusBadRequest,
			contains: []string{`role="alert"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockStylistService(t)
			tt.setup(svc)
			h := newStylistHandler(svc, nil)
			req := httptest.NewRequest(http.MethodPost, "/ask", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			rec := httptest.NewRecorder()

			h.Ask(rec, req)

			require.Equal(t, tt.wantCode, rec.Code)
			assert.Equal(t, tt.wantPush, rec.Header().Get("HX-Push-Url"))
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, rec.Body.String(), unwanted)
			}
		})
	}
}

func TestUnitStylistHandlerShow(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	conversationID := uuid.Must(uuid.NewV7())
	shirtID := uuid.Must(uuid.NewV7())
	goneID := uuid.Must(uuid.NewV7())
	conversation := service.StylistConversation{ID: conversationID, Title: "Interview outfit"}
	messages := []service.StylistMessage{
		{Role: service.StylistRoleUser, Parts: []service.StylistPart{{Kind: service.StylistPartProse, Text: "What for Thursday?"}}},
		{Role: service.StylistRoleAssistant, Parts: []service.StylistPart{
			{Kind: service.StylistPartProse, Text: "Try the shirt"},
			{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{shirtID, goneID}},
			{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{goneID}},
		}},
	}
	withConversation := func(svc *mocks.MockStylistService, items *mocks.MockStylistItems) {
		svc.EXPECT().Conversation(mock.Anything, userID, conversationID).Return(conversation, messages, nil)
		svc.EXPECT().ListConversations(mock.Anything, userID, "").Return([]service.StylistConversation{conversation}, nil)
		items.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{shirtID, goneID, goneID}).
			Return([]service.Item{{ID: shirtID, Name: "Blue shirt", Category: "Tops"}}, nil)
	}
	kiritimati := clock.Resolve("Pacific/Kiritimati")

	tests := []struct {
		name        string
		path        string
		zone        *time.Location
		handle      func(h *handlers.StylistHandler) http.HandlerFunc
		setup       func(svc *mocks.MockStylistService, items *mocks.MockStylistItems)
		wantCode    int
		wantOutfits int
		contains    []string
		notContain  []string
	}{
		{
			name:   "ask opens the most recent conversation",
			path:   "/ask",
			handle: func(h *handlers.StylistHandler) http.HandlerFunc { return h.Show },
			setup: func(svc *mocks.MockStylistService, items *mocks.MockStylistItems) {
				svc.EXPECT().LatestConversation(mock.Anything, userID).Return(conversation, nil)
				withConversation(svc, items)
			},
			wantCode:    http.StatusOK,
			wantOutfits: 1,
			contains:    []string{"What for Thursday?", "Try the shirt", "Blue shirt", `value="` + conversationID.String() + `"`},
			notContain:  []string{"What are we dressing for?"},
		},
		{
			name:   "ask with no conversations shows the start screen without a sidebar",
			path:   "/ask",
			handle: func(h *handlers.StylistHandler) http.HandlerFunc { return h.Show },
			setup: func(svc *mocks.MockStylistService, items *mocks.MockStylistItems) {
				svc.EXPECT().LatestConversation(mock.Anything, userID).Return(service.StylistConversation{}, service.ErrConversationNotFound)
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(nil, nil)
				items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			},
			wantCode:   http.StatusOK,
			contains:   []string{"What are we dressing for?", `id="ask-root"`, `name="view" value="start"`, `hx-target="#ask-root"`},
			notContain: []string{`id="ask-sidebar"`, "Recent chats", `id="ask-thread"`},
		},
		{
			name:   "q prefills the composer",
			path:   fmt.Sprintf("/ask?q=%s", url.QueryEscape(`Which "jumper" do I wear least?`)),
			handle: func(h *handlers.StylistHandler) http.HandlerFunc { return h.Show },
			setup: func(svc *mocks.MockStylistService, items *mocks.MockStylistItems) {
				svc.EXPECT().LatestConversation(mock.Anything, userID).Return(service.StylistConversation{}, service.ErrConversationNotFound)
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(nil, nil)
				items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			},
			wantCode: http.StatusOK,
			contains: []string{`x-data="{ message: &#34;Which \&#34;jumper\&#34; do I wear least?&#34;, drawer: false }"`},
		},
		{
			name:   "start prompts use today in the user's zone",
			path:   "/ask/new",
			zone:   kiritimati,
			handle: func(h *handlers.StylistHandler) http.HandlerFunc { return h.New },
			setup: func(svc *mocks.MockStylistService, items *mocks.MockStylistItems) {
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return(nil, nil)
				items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			},
			wantCode: http.StatusOK,
			contains: []string{askGreetingAt(time.Now().In(kiritimati))},
		},
		{
			name:   "new chat with history shows the start screen and recent chats",
			path:   "/ask/new",
			handle: func(h *handlers.StylistHandler) http.HandlerFunc { return h.New },
			setup: func(svc *mocks.MockStylistService, items *mocks.MockStylistItems) {
				svc.EXPECT().ListConversations(mock.Anything, userID, "").Return([]service.StylistConversation{conversation}, nil)
				items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			},
			wantCode:   http.StatusOK,
			contains:   []string{"What are we dressing for?", "Recent chats", `id="ask-sidebar"`, "Interview outfit"},
			notContain: []string{fmt.Sprintf(`href="/ask/%s" aria-current="page"`, conversationID)},
		},
		{
			name:        "conversation by id",
			path:        "/ask/" + conversationID.String(),
			handle:      func(h *handlers.StylistHandler) http.HandlerFunc { return h.ShowConversation },
			setup:       withConversation,
			wantCode:    http.StatusOK,
			wantOutfits: 1,
			contains:    []string{"What for Thursday?", `aria-current="page"`},
		},
		{
			name:   "someone else's conversation is a 404",
			path:   "/ask/" + conversationID.String(),
			handle: func(h *handlers.StylistHandler) http.HandlerFunc { return h.ShowConversation },
			setup: func(svc *mocks.MockStylistService, _ *mocks.MockStylistItems) {
				svc.EXPECT().Conversation(mock.Anything, userID, conversationID).Return(service.StylistConversation{}, nil, service.ErrConversationNotFound)
			},
			wantCode: http.StatusNotFound,
		},
		{
			name:     "malformed id is a 404",
			path:     "/ask/nope",
			handle:   func(h *handlers.StylistHandler) http.HandlerFunc { return h.ShowConversation },
			setup:    func(*mocks.MockStylistService, *mocks.MockStylistItems) {},
			wantCode: http.StatusNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockStylistService(t)
			items := mocks.NewMockStylistItems(t)
			tt.setup(svc, items)
			h := newStylistHandler(svc, items)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /ask", tt.handle(h))
			mux.HandleFunc("GET /ask/{id}", tt.handle(h))
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			ctx := auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true})
			if tt.zone != nil {
				ctx = clock.WithLocation(ctx, tt.zone)
			}
			req = req.WithContext(ctx)
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			require.Equal(t, tt.wantCode, rec.Code)
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, rec.Body.String(), unwanted)
			}
			assert.Equal(t, tt.wantOutfits, strings.Count(rec.Body.String(), "Suggested outfit"), "outfits whose items are all gone are skipped")
		})
	}
}

func TestUnitStylistHandlerConversations(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	activeID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		query    string
		setup    func(svc *mocks.MockStylistService)
		contains []string
	}{
		{
			name:  "filters by the search and keeps the active row highlighted",
			query: "?q=+brunch+&conversation_id=" + activeID.String(),
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().ListConversations(mock.Anything, userID, "brunch").
					Return([]service.StylistConversation{{ID: activeID, Title: "Sunday brunch"}}, nil)
			},
			contains: []string{"Sunday brunch", `aria-current="page"`},
		},
		{
			name:  "no matches",
			query: "?q=tux",
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().ListConversations(mock.Anything, userID, "tux").Return(nil, nil)
			},
			contains: []string{"No chats match “tux”."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockStylistService(t)
			tt.setup(svc)
			h := newStylistHandler(svc, nil)
			req := httptest.NewRequest(http.MethodGet, "/ask/conversations"+tt.query, nil)
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			rec := httptest.NewRecorder()

			h.Conversations(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
		})
	}
}

func TestUnitStylistHandlerRename(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		body     string
		setup    func(svc *mocks.MockStylistService)
		wantCode int
		wantRetg string
		contains []string
	}{
		{
			name: "returns the renamed row with a toast",
			body: `{"title":"  Thursday   interview ","active":"true"}`,
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().RenameConversation(mock.Anything, service.RenameConversationInput{UserID: userID, ID: id, Title: "Thursday interview"}).
					Return(service.StylistConversation{ID: id, Title: "Thursday interview"}, nil)
			},
			wantCode: http.StatusOK,
			contains: []string{"Thursday interview", `aria-current="page"`, "Chat renamed", `hx-swap-oob`},
		},
		{
			name:     "title is required",
			body:     `{"title":"   "}`,
			setup:    func(*mocks.MockStylistService) {},
			wantCode: http.StatusBadRequest,
			wantRetg: "#ask-rename-errors-" + id.String(),
			contains: []string{`role="alert"`},
		},
		{
			name:     "title is at most 80 characters",
			body:     `{"title":"` + strings.Repeat("a", 81) + `"}`,
			setup:    func(*mocks.MockStylistService) {},
			wantCode: http.StatusBadRequest,
			wantRetg: "#ask-rename-errors-" + id.String(),
			contains: []string{"Use at most 80 characters."},
		},
		{
			name: "someone else's conversation is not found",
			body: `{"title":"Hacked"}`,
			setup: func(svc *mocks.MockStylistService) {
				svc.EXPECT().RenameConversation(mock.Anything, mock.Anything).Return(service.StylistConversation{}, service.ErrConversationNotFound)
			},
			wantCode: http.StatusNotFound,
			contains: []string{"Chat not found"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockStylistService(t)
			tt.setup(svc)
			h := newStylistHandler(svc, nil)
			req := httptest.NewRequest(http.MethodPut, "/ask/conversations/"+id.String(), strings.NewReader(tt.body))
			req.SetPathValue("id", id.String())
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			rec := httptest.NewRecorder()

			h.Rename(rec, req)

			require.Equal(t, tt.wantCode, rec.Code)
			assert.Equal(t, tt.wantRetg, rec.Header().Get("HX-Retarget"))
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
		})
	}
}

func TestUnitStylistHandlerDelete(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		query        string
		err          error
		wantCode     int
		wantRedirect string
		wantFlash    bool
		contains     []string
	}{
		{name: "another chat is removed from the list with a toast", wantCode: http.StatusOK, contains: []string{"Chat deleted"}},
		{name: "the open chat redirects to ask with a flash", query: "?active=true", wantCode: http.StatusOK, wantRedirect: "/ask", wantFlash: true},
		{name: "someone else's chat is not found", err: service.ErrConversationNotFound, wantCode: http.StatusNotFound, contains: []string{"Chat not found"}},
		{name: "store failure", err: assert.AnError, wantCode: http.StatusInternalServerError, contains: []string{"Failed to delete chat"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockStylistService(t)
			svc.EXPECT().DeleteConversation(mock.Anything, userID, id).Return(tt.err)
			h := newStylistHandler(svc, nil)
			req := httptest.NewRequest(http.MethodDelete, "/ask/conversations/"+id.String()+tt.query, nil)
			req.SetPathValue("id", id.String())
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			rec := httptest.NewRecorder()

			h.Delete(rec, req)

			require.Equal(t, tt.wantCode, rec.Code)
			assert.Equal(t, tt.wantRedirect, rec.Header().Get("HX-Redirect"))
			assert.Equal(t, tt.wantFlash, slices.ContainsFunc(rec.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == flash.CookieName }))
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
		})
	}
}

func TestUnitStylistHandlerWear(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	newHandler := func(outfits handlers.StylistOutfits, calendar handlers.StylistCalendar) *handlers.StylistHandler {
		return handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
			Service:  mocks.NewMockStylistService(t),
			Outfits:  outfits,
			Calendar: calendar,
			Validate: validator.New(),
		})
	}

	do := func(h *handlers.StylistHandler, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/ask/wear", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
		rec := httptest.NewRecorder()
		h.Wear(rec, req)
		return rec
	}

	t.Run("no item ids", func(t *testing.T) {
		h := newHandler(mocks.NewMockStylistOutfits(t), mocks.NewMockStylistCalendar(t))

		rec := do(h, "date=")

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid item id", func(t *testing.T) {
		h := newHandler(mocks.NewMockStylistOutfits(t), mocks.NewMockStylistCalendar(t))

		rec := do(h, "item_ids=not-a-uuid")

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid date", func(t *testing.T) {
		h := newHandler(mocks.NewMockStylistOutfits(t), mocks.NewMockStylistCalendar(t))

		rec := do(h, "item_ids="+itemID.String()+"&date=31-02-2020")

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("wear today", func(t *testing.T) {
		outfits := mocks.NewMockStylistOutfits(t)
		calendar := mocks.NewMockStylistCalendar(t)
		outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.MatchedBy(func(in service.CreateOutfitInput) bool {
			return slices.Equal(in.ItemIDs, []uuid.UUID{itemID}) && in.Name != ""
		})).Return(service.Outfit{ID: outfitID}, nil)
		calendar.EXPECT().SetOutfitDay(mock.Anything, mock.Anything, mock.Anything, outfitID).Return(service.OutfitDay{}, nil)

		rec := do(newHandler(outfits, calendar), "item_ids="+itemID.String())

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "Worn today")
	})

	t.Run("plan future day", func(t *testing.T) {
		outfits := mocks.NewMockStylistOutfits(t)
		calendar := mocks.NewMockStylistCalendar(t)
		outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{ID: outfitID}, nil)
		calendar.EXPECT().SetOutfitDay(mock.Anything, mock.Anything, mock.Anything, outfitID).Return(service.OutfitDay{}, nil)

		rec := do(newHandler(outfits, calendar), "item_ids="+itemID.String()+"&date=2099-01-15")

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "Planned for")
	})

	t.Run("reused outfit links to the original", func(t *testing.T) {
		outfits := mocks.NewMockStylistOutfits(t)
		calendar := mocks.NewMockStylistCalendar(t)
		outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).
			Return(service.Outfit{ID: outfitID, Name: "Navy Knit Shop Run", Reused: true}, nil)
		calendar.EXPECT().SetOutfitDay(mock.Anything, mock.Anything, mock.Anything, outfitID).Return(service.OutfitDay{}, nil)

		rec := do(newHandler(outfits, calendar), fmt.Sprintf("item_ids=%s", itemID))

		require.Equal(t, http.StatusOK, rec.Code)
		html := rec.Body.String()
		assert.Contains(t, html, "Used your existing outfit")
		assert.Contains(t, html, "Navy Knit Shop Run")
		assert.Contains(t, html, fmt.Sprintf(`href="/outfits/%s"`, outfitID))
	})

	t.Run("create outfit error", func(t *testing.T) {
		outfits := mocks.NewMockStylistOutfits(t)
		calendar := mocks.NewMockStylistCalendar(t)
		outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{}, assert.AnError)

		rec := do(newHandler(outfits, calendar), "item_ids="+itemID.String())

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})

	t.Run("set day error", func(t *testing.T) {
		outfits := mocks.NewMockStylistOutfits(t)
		calendar := mocks.NewMockStylistCalendar(t)
		outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{ID: outfitID}, nil)
		calendar.EXPECT().SetOutfitDay(mock.Anything, mock.Anything, mock.Anything, outfitID).Return(service.OutfitDay{}, assert.AnError)

		rec := do(newHandler(outfits, calendar), "item_ids="+itemID.String())

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})
}

func newStylistHandler(svc handlers.StylistService, items handlers.StylistItems) *handlers.StylistHandler {
	return handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  svc,
		Items:    items,
		Validate: validator.New(),
	})
}

func askGreetingAt(now time.Time) string {
	switch h := now.Hour(); {
	case h < 12:
		return "Morning!"
	case h < 18:
		return "Afternoon!"
	default:
		return "Evening!"
	}
}
