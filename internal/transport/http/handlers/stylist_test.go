package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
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
	connect := `sse-connect="/ask/stream?turn=` + turnID.String() + `"`

	tests := []struct {
		name       string
		body       string
		wantCode   int
		wantTurn   bool
		contains   []string
		notContain []string
	}{
		{
			name:       "card view returns only the stream",
			body:       "message=dress+me",
			wantCode:   http.StatusOK,
			wantTurn:   true,
			contains:   []string{connect},
			notContain: []string{"dress me", "bg-secondary"},
		},
		{
			name:     "chat view echoes the message in a bubble",
			body:     "message=dress+me&view=chat",
			wantCode: http.StatusOK,
			wantTurn: true,
			contains: []string{connect, "dress me", "bg-secondary", `id="ask-errors" hx-swap-oob="innerHTML"`},
		},
		{
			name:     "unknown view is rejected",
			body:     "message=dress+me&view=widget",
			wantCode: http.StatusBadRequest,
			contains: []string{`role="alert"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockStylistService(t)
			if tt.wantTurn {
				svc.EXPECT().BeginTurn(mock.Anything, service.BeginTurnInput{UserID: userID, Latest: true, Message: "dress me"}).Return(service.StylistTurn{ID: turnID}, nil)
			}
			h := handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
				Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
				Service:  svc,
				Validate: validator.New(),
			})
			req := httptest.NewRequest(http.MethodPost, "/ask", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			rec := httptest.NewRecorder()

			h.Ask(rec, req)

			require.Equal(t, tt.wantCode, rec.Code)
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
	h := handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  mocks.NewMockStylistService(t),
		Validate: validator.New(),
	})
	req := httptest.NewRequest(http.MethodGet, "/ask", nil)
	req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
	rec := httptest.NewRecorder()

	h.Show(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `id="ask-thread"`)
	assert.Contains(t, rec.Body.String(), `name="view" value="chat"`)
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
