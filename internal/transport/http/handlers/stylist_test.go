package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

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
		svc.EXPECT().BeginTurn(mock.Anything, userID, "dress me").Return(turnID, nil)
		h := newHandler(svc)

		rec := do(h, "message=dress+me")

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `sse-connect="/ask/stream?turn=`+turnID.String()+`"`)
	})

	t.Run("begin turn error", func(t *testing.T) {
		svc := mocks.NewMockStylistService(t)
		svc.EXPECT().BeginTurn(mock.Anything, userID, "dress me").Return(uuid.Nil, assert.AnError)
		h := newHandler(svc)

		rec := do(h, "message=dress+me")

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})
}
