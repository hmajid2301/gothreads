package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type SizesService interface {
	Page(ctx context.Context) (service.SizesPage, error)
	SetMeasurements(ctx context.Context, userID uuid.UUID, inputs map[service.MeasurementKind]string) error
	SaveMySize(ctx context.Context, userID uuid.UUID, in service.MySize) (service.MySize, error)
	DeleteMySize(ctx context.Context, id uuid.UUID) error
}

type UnitsSetter interface {
	SetUnits(ctx context.Context, userID uuid.UUID, u service.Units) error
}

type SizesHandler struct {
	logger   *slog.Logger
	sizes    SizesService
	units    UnitsSetter
	validate *validator.Validate
}

type NewSizesHandlerInput struct {
	Logger   *slog.Logger
	Sizes    SizesService
	Units    UnitsSetter
	Validate *validator.Validate
}

func NewSizesHandler(in NewSizesHandlerInput) *SizesHandler {
	return &SizesHandler{logger: in.Logger, sizes: in.Sizes, units: in.Units, validate: in.Validate}
}

type setUnitsRequest struct {
	Units string `json:"units" validate:"oneof=metric imperial"`
}

type setMeasurementsRequest struct {
	Measurements map[string]string `json:"measurements" validate:"dive,keys,oneof=height chest waist hips inside_leg neck shoulder sleeve foot_length foot_width weight,endkeys,max=10"`
}

type saveMySizeRequest struct {
	Category string `json:"category" validate:"oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	System   string `json:"system" validate:"required,max=20"`
	Value    string `json:"value" validate:"required,max=20"`
	Brand    string `json:"brand" validate:"max=100"`
}

func (h *SizesHandler) Show(w http.ResponseWriter, r *http.Request) {
	page, err := h.sizes.Page(r.Context())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get sizes page", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.Sizes(page)).ServeHTTP(w, r)
}

func (h *SizesHandler) SetUnits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setUnitsRequest
	if !h.decode(w, r, &req) {
		return
	}
	if err := h.units.SetUnits(ctx, user.UserID, service.Units(req.Units)); err != nil {
		h.logger.ErrorContext(ctx, "failed to set units", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save units")
		return
	}
	h.renderPage(w, r, "Units updated", pages.SizesMeasurements)
}

func (h *SizesHandler) SetMeasurements(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setMeasurementsRequest
	if !h.decode(w, r, &req) {
		return
	}
	inputs := make(map[service.MeasurementKind]string, len(req.Measurements))
	for kind, value := range req.Measurements {
		inputs[service.MeasurementKind(kind)] = value
	}
	if err := h.sizes.SetMeasurements(ctx, user.UserID, inputs); err != nil {
		var measurementErr service.MeasurementError
		if errors.As(err, &measurementErr) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("%s isn't a valid measurement (%s)", measurementErr.Kind.Label(), measurementErr.Kind))
			return
		}
		h.logger.ErrorContext(ctx, "failed to save measurements", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save measurements")
		return
	}
	h.renderPage(w, r, "Measurements saved", pages.SizesMeasurements)
}

func (h *SizesHandler) SaveMySize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req saveMySizeRequest
	if !h.decode(w, r, &req) {
		return
	}
	_, err := h.sizes.SaveMySize(ctx, user.UserID, service.MySize{
		Category: req.Category,
		Brand:    strings.TrimSpace(req.Brand),
		Size:     service.Size{System: service.SizeSystem(req.System), Value: req.Value},
	})
	if err != nil {
		if msg, ok := sizeErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		h.logger.ErrorContext(ctx, "failed to save my size", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save size")
		return
	}
	h.renderPage(w, r, "Size saved", pages.SizesMine)
}

func (h *SizesHandler) DeleteMySize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid size id")
		return
	}
	if err := h.sizes.DeleteMySize(ctx, id); err != nil {
		if errors.Is(err, service.ErrNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Size not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete my size", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete size")
		return
	}
	h.renderPage(w, r, "Size removed", pages.SizesMine)
}

func (h *SizesHandler) decode(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return false
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return false
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return false
	}
	return true
}

func (h *SizesHandler) renderPage(w http.ResponseWriter, r *http.Request, message string, fragment func(service.SizesPage) templ.Component) {
	page, err := h.sizes.Page(r.Context())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get sizes page", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load sizes")
		return
	}
	templ.Handler(templ.Join(fragment(page), components.Toast(message, components.ToastSuccess))).ServeHTTP(w, r)
}
