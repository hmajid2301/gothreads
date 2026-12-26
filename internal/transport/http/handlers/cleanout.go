package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type CleanoutService interface {
	Open(ctx context.Context) (service.CleanoutDeck, error)
	Start(ctx context.Context, scope service.CleanoutScope) (service.CleanoutDeck, error)
	Decide(ctx context.Context, in service.CleanoutDecisionInput) (service.CleanoutDeck, error)
	Undo(ctx context.Context, sessionID uuid.UUID) (service.CleanoutDeck, error)
	Discard(ctx context.Context, sessionID uuid.UUID) error
	Scopes(ctx context.Context) ([]service.CleanoutScopeOption, error)
}

type CleanoutHandler struct {
	logger   *slog.Logger
	service  CleanoutService
	validate *validator.Validate
}

type NewCleanoutHandlerInput struct {
	Logger   *slog.Logger
	Service  CleanoutService
	Validate *validator.Validate
}

func NewCleanoutHandler(in NewCleanoutHandlerInput) *CleanoutHandler {
	return &CleanoutHandler{logger: in.Logger, service: in.Service, validate: in.Validate}
}

type cleanoutStartRequest struct {
	Scope    string `json:"scope" validate:"required,oneof=all category not_worn"`
	Category string `json:"category" validate:"required_if=Scope category,max=50"`
}

type cleanoutDecisionRequest struct {
	SessionID string `json:"session_id" validate:"required,uuid"`
	ItemID    string `json:"item_id" validate:"required,uuid"`
	Decision  string `json:"decision" validate:"required,oneof=keep sell donate repair skip"`
}

type cleanoutUndoRequest struct {
	SessionID string `json:"session_id" validate:"required,uuid"`
}

func (h *CleanoutHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	deck, err := h.service.Open(ctx)
	switch {
	case errors.Is(err, service.ErrNotFound):
		scopes, err := h.service.Scopes(ctx)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list clean-out scopes", slog.Any("error", err))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		templ.Handler(pages.CleanoutPage(pages.CleanoutView{Scopes: scopes})).ServeHTTP(w, r)
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to open clean-out session", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	default:
		templ.Handler(pages.CleanoutPage(pages.CleanoutView{Deck: &deck})).ServeHTTP(w, r)
	}
}

func (h *CleanoutHandler) Start(w http.ResponseWriter, r *http.Request) {
	var req cleanoutStartRequest
	if !h.decode(w, r, &req) {
		return
	}
	scope := service.CleanoutScope{}
	switch req.Scope {
	case "category":
		scope.Category = req.Category
	case "not_worn":
		scope.NotWornMonths = service.CleanoutNotWornMonths
	}
	deck, err := h.service.Start(r.Context(), scope)
	if err != nil {
		h.fail(w, r, err, "Failed to start the clean-out")
		return
	}
	if deck.Session.Scope != scope {
		h.renderDeck(w, r, deck, components.Toast("Carrying on your open clean-out", components.ToastInfo))
		return
	}
	h.renderDeck(w, r, deck)
}

func (h *CleanoutHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var req cleanoutDecisionRequest
	if !h.decode(w, r, &req) {
		return
	}
	deck, err := h.service.Decide(r.Context(), service.CleanoutDecisionInput{
		SessionID: uuid.FromStringOrNil(req.SessionID),
		ItemID:    uuid.FromStringOrNil(req.ItemID),
		Decision:  req.Decision,
	})
	if errors.Is(err, service.ErrNotFound) {
		h.redeal(w, r, uuid.FromStringOrNil(req.SessionID))
		return
	}
	if err != nil {
		h.fail(w, r, err, "Failed to save the decision")
		return
	}
	h.renderDeck(w, r, deck)
}

func (h *CleanoutHandler) Undo(w http.ResponseWriter, r *http.Request) {
	var req cleanoutUndoRequest
	if !h.decode(w, r, &req) {
		return
	}
	deck, err := h.service.Undo(r.Context(), uuid.FromStringOrNil(req.SessionID))
	if errors.Is(err, service.ErrNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Nothing to undo")
		return
	}
	if err != nil {
		h.fail(w, r, err, "Failed to undo")
		return
	}
	h.renderDeck(w, r, deck)
}

func (h *CleanoutHandler) Discard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessionID, ok := pathID(w, r, "id", "Invalid clean-out")
	if !ok {
		return
	}
	if err := h.service.Discard(ctx, sessionID); err != nil && !errors.Is(err, service.ErrNotFound) {
		h.fail(w, r, err, "Failed to end the clean-out")
		return
	}
	scopes, err := h.service.Scopes(ctx)
	if err != nil {
		h.fail(w, r, err, "Failed to load the clean-out")
		return
	}
	templ.Handler(templ.Join(
		pages.CleanoutBody(pages.CleanoutView{Scopes: scopes}),
		components.Toast("Clean-out ended", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CleanoutHandler) decode(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return false
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return false
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.CleanoutErrorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return false
	}
	return true
}

func (h *CleanoutHandler) redeal(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID) {
	deck, err := h.service.Open(r.Context())
	if errors.Is(err, service.ErrNotFound) || (err == nil && deck.Session.ID != sessionID) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "That clean-out has ended. Reload to carry on.")
		return
	}
	if err != nil {
		h.fail(w, r, err, "Failed to save the decision")
		return
	}
	h.renderDeck(w, r, deck, components.Toast("That piece is no longer in your wardrobe", components.ToastInfo))
}

func (h *CleanoutHandler) renderDeck(w http.ResponseWriter, r *http.Request, deck service.CleanoutDeck, extra ...templ.Component) {
	view := pages.CleanoutView{Deck: &deck}
	parts := append([]templ.Component{pages.CleanoutBody(view), pages.CleanoutStatus(view)}, extra...)
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *CleanoutHandler) fail(w http.ResponseWriter, r *http.Request, err error, message string) {
	if errors.Is(err, service.ErrInvalidCleanoutScope) || errors.Is(err, service.ErrInvalidCleanoutDecision) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	h.logger.ErrorContext(r.Context(), "clean-out request failed", slog.String("message", message), slog.Any("error", err))
	response.ErrorWithToast(w, r, http.StatusInternalServerError, message)
}
