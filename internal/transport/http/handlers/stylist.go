package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type StylistService interface {
	BeginTurn(ctx context.Context, userID uuid.UUID, message string) (uuid.UUID, error)
}

type StylistHandler struct {
	logger   *slog.Logger
	service  StylistService
	validate *validator.Validate
}

type NewStylistHandlerInput struct {
	Logger   *slog.Logger
	Service  StylistService
	Validate *validator.Validate
}

func NewStylistHandler(input NewStylistHandlerInput) *StylistHandler {
	return &StylistHandler{logger: input.Logger, service: input.Service, validate: input.Validate}
}

func (h *StylistHandler) Ask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse ask form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	form := struct {
		Message string `json:"message" validate:"required,max=2000"`
	}{Message: strings.TrimSpace(r.PostFormValue("message"))}

	if err := h.validate.Struct(form); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			w.Header().Set("HX-Retarget", "#ask-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	turnID, err := h.service.BeginTurn(ctx, user.UserID, form.Message)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to begin stylist turn", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start")
		return
	}

	templ.Handler(pages.AskConnect(turnID)).ServeHTTP(w, r)
}
