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

type OccasionService interface {
	List(ctx context.Context) ([]service.Occasion, error)
	Ensure(ctx context.Context, name string) (service.Occasion, error)
	Rename(ctx context.Context, id uuid.UUID, name string) (service.Occasion, error)
	Archive(ctx context.Context, id uuid.UUID) (service.Occasion, error)
}

type occasionNameRequest struct {
	Name string `json:"name" validate:"required,max=32"`
}

type OccasionHandler struct {
	logger   *slog.Logger
	service  OccasionService
	validate *validator.Validate
}

func NewOccasionHandler(logger *slog.Logger, svc OccasionService, validate *validator.Validate) *OccasionHandler {
	return &OccasionHandler{logger: logger, service: svc, validate: validate}
}

func (h *OccasionHandler) List(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, "")
}

func (h *OccasionHandler) Add(w http.ResponseWriter, r *http.Request) {
	name, ok := h.decodeName(w, r)
	if !ok {
		return
	}
	occasion, err := h.service.Ensure(r.Context(), name)
	if err != nil {
		h.writeError(w, r, err, "failed to add occasion")
		return
	}
	h.render(w, r, fmt.Sprintf("Saved %s", occasion.Name))
}

func (h *OccasionHandler) Rename(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOccasionID(w, r)
	if !ok {
		return
	}
	name, ok := h.decodeName(w, r)
	if !ok {
		return
	}
	occasion, err := h.service.Rename(r.Context(), id, name)
	if err != nil {
		h.writeError(w, r, err, "failed to rename occasion")
		return
	}
	h.render(w, r, fmt.Sprintf("Renamed to %s", occasion.Name))
}

func (h *OccasionHandler) Archive(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOccasionID(w, r)
	if !ok {
		return
	}
	occasion, err := h.service.Archive(r.Context(), id)
	if err != nil {
		h.writeError(w, r, err, "failed to archive occasion")
		return
	}
	h.render(w, r, fmt.Sprintf("Archived %s", occasion.Name))
}

func (h *OccasionHandler) render(w http.ResponseWriter, r *http.Request, toast string) {
	ctx := r.Context()
	occasions, err := h.service.List(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list occasions", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load occasions")
		return
	}
	parts := []templ.Component{pages.OccasionSettings(occasions)}
	if toast != "" {
		parts = append(parts, components.Toast(toast, components.ToastSuccess))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *OccasionHandler) decodeName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req occasionNameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return "", false
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return "", false
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return "", false
	}
	return req.Name, true
}

func (h *OccasionHandler) writeError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, service.ErrInvalidOccasionName):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Occasion names are 1 to 32 characters")
	case errors.Is(err, service.ErrOccasionExists):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Occasion already exists")
	case errors.Is(err, service.ErrOccasionNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Occasion not found")
	default:
		h.logger.ErrorContext(r.Context(), msg, slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save occasion")
	}
}

func parseOccasionID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid occasion")
		return uuid.Nil, false
	}
	return id, true
}
