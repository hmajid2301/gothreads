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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type ColourOverrideService interface {
	List(ctx context.Context) ([]service.ColourOverride, error)
	Set(ctx context.Context, input service.SetColourOverrideInput) (service.ColourOverride, error)
	Remove(ctx context.Context, a, b string) error
}

type colourOverrideRequest struct {
	SwatchA string `json:"swatch_a" validate:"required,swatch"`
	SwatchB string `json:"swatch_b" validate:"required,swatch,not_pattern_pair=SwatchA"`
	Verdict string `json:"verdict" validate:"required,oneof=clash fine"`
}

type ColourOverrideHandler struct {
	logger   *slog.Logger
	service  ColourOverrideService
	validate *validator.Validate
}

func NewColourOverrideHandler(logger *slog.Logger, svc ColourOverrideService, validate *validator.Validate) *ColourOverrideHandler {
	return &ColourOverrideHandler{logger: logger, service: svc, validate: validate}
}

func (h *ColourOverrideHandler) List(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, "")
}

func (h *ColourOverrideHandler) Set(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req colourOverrideRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.ColourPairErrorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	_, err := h.service.Set(ctx, service.SetColourOverrideInput{UserID: user.UserID, A: req.SwatchA, B: req.SwatchB, Verdict: req.Verdict})
	if err != nil {
		h.writeError(w, r, err, "failed to set colour override")
		return
	}
	h.render(w, r, "Colour pair saved")
}

func (h *ColourOverrideHandler) Remove(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := h.service.Remove(r.Context(), q.Get("a"), q.Get("b")); err != nil {
		h.writeError(w, r, err, "failed to remove colour override")
		return
	}
	h.render(w, r, "Colour pair removed")
}

func (h *ColourOverrideHandler) render(w http.ResponseWriter, r *http.Request, toast string) {
	ctx := r.Context()
	overrides, err := h.service.List(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list colour overrides", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load colour pairs")
		return
	}
	parts := []templ.Component{pages.ColourPairs(overrides, service.ColourGrid(overrides)), pages.ColourPairsValue(len(overrides), true)}
	if toast != "" {
		parts = append(parts, components.Toast(toast, components.ToastSuccess))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *ColourOverrideHandler) writeError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, service.ErrInvalidSwatchPair), errors.Is(err, service.ErrInvalidVerdict):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid colour pair")
	default:
		h.logger.ErrorContext(r.Context(), msg, slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save colour pair")
	}
}
