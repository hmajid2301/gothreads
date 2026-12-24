package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type FormalityBackfillService interface {
	FormalityCounter
	Review(ctx context.Context, userID uuid.UUID) (service.FormalityReview, error)
	Enqueue(ctx context.Context, userID uuid.UUID) error
	Accept(ctx context.Context, in service.AcceptFormalityInput) (int, error)
}

type FormalityHandler struct {
	logger   *slog.Logger
	service  FormalityBackfillService
	validate *validator.Validate
}

type NewFormalityHandlerInput struct {
	Logger   *slog.Logger
	Service  FormalityBackfillService
	Validate *validator.Validate
}

func NewFormalityHandler(input NewFormalityHandlerInput) *FormalityHandler {
	return &FormalityHandler{logger: input.Logger, service: input.Service, validate: input.Validate}
}

func (h *FormalityHandler) Review(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	review, err := h.service.Review(ctx, user.UserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load formality review", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.FormalityReview(review)).ServeHTTP(w, r)
}

func (h *FormalityHandler) Start(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := h.service.Enqueue(ctx, user.UserID); err != nil {
		if errors.Is(err, service.ErrNothingToBackfill) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Every item already has a formality")
			return
		}
		h.logger.ErrorContext(ctx, "failed to start formality suggestions", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start formality suggestions")
		return
	}

	missing, err := h.service.MissingFormalityCount(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to count items missing formality", slog.Any("error", err))
	}
	templ.Handler(pages.FormalityReviewState(service.FormalityReview{
		State:   service.FormalityBackfillState{Status: service.FormalityBackfillRunning},
		Missing: missing,
	})).ServeHTTP(w, r)
}

type acceptFormalityRequest struct {
	ItemIDs     stringList `json:"item_ids" validate:"required,min=1,max=400,dive,uuid"`
	Formalities stringList `json:"formalities" validate:"required,min=1,max=400,dive,omitempty,oneof=casual smart_casual smart formal"`
}

func (h *FormalityHandler) Accept(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)

	var req acceptFormalityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if len(req.ItemIDs) != len(req.Formalities) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	choices := make([]service.FormalitySuggestion, len(req.ItemIDs))
	for i, raw := range req.ItemIDs {
		choices[i] = service.FormalitySuggestion{ItemID: uuid.FromStringOrNil(raw), Formality: req.Formalities[i]}
	}
	n, err := h.service.Accept(ctx, service.AcceptFormalityInput{Choices: choices})
	if err != nil {
		if errors.Is(err, service.ErrInvalidFormality) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		h.logger.ErrorContext(ctx, "failed to save formality review", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save formality")
		return
	}

	if err := flash.Set(w, r, flash.Message{Kind: flash.FormalitySaved, N: n}); err != nil {
		h.logger.ErrorContext(ctx, "failed to set flash", slog.Any("error", err), slog.String("kind", string(flash.FormalitySaved)))
	}
	w.Header().Set("HX-Redirect", "/wardrobe")
}
