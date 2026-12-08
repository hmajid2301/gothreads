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
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type SettingsService interface {
	GetSettings(ctx context.Context) (service.Settings, error)
	SetLocation(ctx context.Context, userID uuid.UUID, query string) (service.Location, error)
	ClearLocation(ctx context.Context, userID uuid.UUID) error
}

type setLocationRequest struct {
	Location string `json:"location" validate:"required,max=100"`
}

type SettingsHandler struct {
	logger   *slog.Logger
	settings SettingsService
	validate *validator.Validate
}

func NewSettingsHandler(logger *slog.Logger, settings SettingsService) *SettingsHandler {
	return &SettingsHandler{logger: logger, settings: settings, validate: validator.New()}
}

func (h *SettingsHandler) ShowSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := h.settings.GetSettings(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get settings", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.Settings(settings)).ServeHTTP(w, r)
}

func (h *SettingsHandler) SetLocation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setLocationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	loc, err := h.settings.SetLocation(ctx, user.UserID, req.Location)
	if err != nil {
		if errors.Is(err, service.ErrLocationNotFound) {
			response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "We couldn't find that place. Try a nearby city.")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set location", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't look up that place right now. Try again later.")
		return
	}

	templ.Handler(templ.Join(
		pages.WeatherLocation(&loc),
		components.Toast("Location saved", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *SettingsHandler) ClearLocation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := h.settings.ClearLocation(ctx, user.UserID); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear location", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clear location")
		return
	}

	templ.Handler(templ.Join(
		pages.WeatherLocation(nil),
		components.Toast("Location cleared", components.ToastSuccess),
	)).ServeHTTP(w, r)
}
